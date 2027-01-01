package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/allow"
	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// hook is this hook's name, which its allow marker starts with.
const hook = "consistent-action-refs"

// repo is the repository run reads with no file arguments: the working
// directory, where pre-commit and prek run hooks. Tests swap it.
var repo fs.FS = os.DirFS(".")

// ref is one remote `uses:`: where it is, the action (or reusable workflow)
// and the version it names. With warn set it is an expression the hook can't
// split, and value holds it whole. With marked set an allow marker leaves it
// out of the comparison: exempt are the nodes a marker can sit on, and markers
// the file's markers, where the marker is recorded as used when the ref's
// version differs from another use of its repository.
type ref struct {
	path    string
	line    int
	action  string
	version string
	value   string
	warn    bool
	marked  bool
	exempt  []*yaml.Node
	markers *allow.Markers
}

// run checks the repository's workflows and actions (see repoFiles) and every
// file in args together, and returns the exit code: 0 when each repository's
// actions are used at one version, 1 when they are used at several, a file can't be read or
// an allow marker exempts nothing.
// Reading the whole repository means a commit that bumps an action in one
// workflow is still compared with the workflows it doesn't touch; args add
// files outside .github, such as an action repository's own action.yml.
func run(args []string, stdout, stderr io.Writer) int {
	files, err := repoFiles(repo)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	for _, file := range args {
		if !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	failed := false
	var refs []ref
	var scanned []scan
	for _, file := range files {
		found, markers, err := checkFile(file)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", file, err)
			failed = true
			continue
		}
		scanned = append(scanned, scan{file, markers})
		for _, r := range found {
			if r.warn {
				_, _ = fmt.Fprintf(stdout, "%s:%d: warning: uses %q, an expression this hook can't check\n", file, r.line, r.value)
				continue
			}
			r.path = file
			refs = append(refs, r)
		}
	}

	// A marked ref is left out of the comparison. Its marker is needed when its
	// version differs from any other use of its repository, marked or not.
	unmarked := slices.DeleteFunc(slices.Clone(refs), func(r ref) bool { return r.marked })
	for _, r := range refs {
		if r.marked {
			if len(otherVersions(refs, r)) > 0 {
				r.markers.Exempt(r.exempt...)
			}
			continue
		}
		others := otherVersions(unmarked, r)
		if len(others) == 0 {
			continue
		}
		// The other version can belong to another action of the repository, so
		// name what was compared.
		in := ""
		if name := repository(r.action); name != r.action {
			in = " (" + name + ")"
		}
		_, _ = fmt.Fprintf(stdout, "%s:%d: %s@%s also used at %s%s\n", r.path, r.line, r.action, r.version, strings.Join(others, ", "), in)
		failed = true
	}
	unneeded := false
	for _, s := range scanned {
		for _, n := range s.markers.Unused() {
			_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", s.path, n.Line, allow.Message(hook))
			unneeded = true
		}
	}
	if failed {
		_, _ = fmt.Fprintln(stderr, "Pin all the actions of one repository to one version, or put `# consistent-action-refs: allow` on a uses: line that has to differ.")
	}
	if unneeded {
		_, _ = fmt.Fprintln(stderr, allow.Hint)
	}
	if failed || unneeded {
		return 1
	}
	return 0
}

// scan is one file read, and its allow markers.
type scan struct {
	path    string
	markers *allow.Markers
}

// repository returns the owner/repo an action or reusable workflow lives in:
// owner/repo/path and owner/repo/.github/workflows/file.yml are both in
// owner/repo. One tag releases everything in it.
func repository(action string) string {
	parts := strings.SplitN(action, "/", 3)
	return strings.Join(parts[:min(len(parts), 2)], "/")
}

// otherVersions returns, sorted, the versions other than r's that refs use
// anything in r's repository at. Names are compared without regard to case, as
// GitHub does; versions are git refs, which are case-sensitive.
func otherVersions(refs []ref, r ref) []string {
	var others []string
	for _, o := range refs {
		if strings.EqualFold(repository(o.action), repository(r.action)) && o.version != r.version && !slices.Contains(others, o.version) {
			others = append(others, o.version)
		}
	}
	slices.Sort(others)
	return others
}

func checkFile(file string) ([]ref, *allow.Markers, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	return check(bytes.NewReader(data))
}

// check returns every remote `uses:` in one workflow or action metadata file,
// in file order: jobs.<id>.uses, jobs.<id>.steps[*].uses and runs.steps[*].uses,
// and the file's allow markers. Whether a marker on a ref with a version is
// needed is up to run, which sees every file.
func check(r io.Reader) ([]ref, *allow.Markers, error) {
	markers := allow.New(hook)
	root, err := yamlnode.Parse(r)
	if err != nil {
		return nil, nil, err
	}

	var refs []ref
	_, jobs := yamlnode.Entry(root, "jobs")
	for _, job := range yamlnode.Pairs(jobs) {
		via := through(nil, job)
		_, uses := yamlnode.Entry(job, "uses")
		refs = appendRef(refs, uses, via, markers)
		_, steps := yamlnode.Entry(job, "steps")
		refs = appendSteps(refs, steps, via, markers)
	}
	_, runs := yamlnode.Entry(root, "runs")
	_, steps := yamlnode.Entry(runs, "steps")
	return appendSteps(refs, steps, through(nil, runs), markers), markers, nil
}

// through returns via, the aliases passed through so far (outermost first),
// with n added when n is an alias.
func through(via []*yaml.Node, n *yaml.Node) []*yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		return append(slices.Clip(via), n)
	}
	return via
}

// appendSteps appends the ref of each step in a steps list.
func appendSteps(refs []ref, steps *yaml.Node, via []*yaml.Node, markers *allow.Markers) []ref {
	via = through(via, steps)
	list := yamlnode.Resolve(steps)
	if list == nil {
		return refs
	}
	for _, step := range list.Content {
		_, uses := yamlnode.Entry(step, "uses")
		refs = appendRef(refs, uses, through(via, step), markers)
	}
	return refs
}

// appendRef appends the ref a `uses:` value names, unless it has no version to
// compare. It is reported where it is used: the outermost alias it was reached
// through (a reused job's alias sits on the job's key line), else its own line.
// An allow marker on the value or on any of those aliases marks it, which
// leaves it out of the comparison, or drops an expression's warning.
func appendRef(refs []ref, uses *yaml.Node, via []*yaml.Node, markers *allow.Markers) []ref {
	if uses == nil {
		return refs
	}
	via = through(via, uses)
	value := yamlnode.Resolve(uses)
	exempt := append([]*yaml.Node{value}, via...)
	markers.Note(exempt...)
	at := value
	if len(via) > 0 {
		at = via[0]
	}
	if strings.Contains(value.Value, "${{") {
		if markers.Exempt(exempt...) {
			return refs
		}
		return append(refs, ref{line: at.Line, value: value.Value, warn: true})
	}
	action, version, found := strings.Cut(value.Value, "@")
	if !found || isLocal(value.Value) {
		return refs
	}
	// A quoted value can carry what reads as a comment; a git ref has no
	// spaces, so it ends at the first one.
	version, _, _ = strings.Cut(strings.TrimSpace(version), " ")
	marked := slices.ContainsFunc(exempt, markers.On)
	return append(refs, ref{line: at.Line, action: action, version: version, marked: marked, exempt: exempt, markers: markers})
}

// isLocal reports whether a uses value names something with no version of its
// own: an action or workflow in this repository, or a Docker image.
func isLocal(v string) bool {
	return strings.HasPrefix(v, "./") || strings.HasPrefix(v, "$/") || strings.HasPrefix(v, "docker://")
}

// repoFiles lists, sorted, every workflow in .github/workflows and every
// composite action's metadata (action.yml or action.yaml) under
// .github/actions in fsys. A missing directory has nothing to list.
func repoFiles(fsys fs.FS) ([]string, error) {
	var files []string
	err := fs.WalkDir(fsys, ".github", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if !d.IsDir() && isRepoFile(p) {
			files = append(files, p)
		}
		return nil
	})
	return files, err
}

// isRepoFile reports whether path is a workflow directly in
// .github/workflows or an action's metadata somewhere under .github/actions.
// fs.FS paths always use slashes, so this uses package path, not filepath.
func isRepoFile(p string) bool {
	ext := path.Ext(p)
	if ext != ".yml" && ext != ".yaml" {
		return false
	}
	if path.Dir(p) == ".github/workflows" {
		return true
	}
	return strings.HasPrefix(p, ".github/actions/") && strings.TrimSuffix(path.Base(p), ext) == "action"
}
