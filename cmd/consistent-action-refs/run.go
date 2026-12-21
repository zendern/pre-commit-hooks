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

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

const allowMarker = "consistent-action-refs: allow"

// repo is the repository run reads with no file arguments: the working
// directory, where pre-commit and prek run hooks. Tests swap it.
var repo fs.FS = os.DirFS(".")

// ref is one remote `uses:`: where it is, the action (or reusable workflow)
// and the version it names. With warn set it is an expression the hook can't
// split, and value holds it whole.
type ref struct {
	path    string
	line    int
	action  string
	version string
	value   string
	warn    bool
}

// run checks the repository's workflows and actions (see repoFiles) and every
// file in args together, and returns the exit code: 0 when each action is
// used at one version, 1 when one is used at several or a file can't be read.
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
	for _, file := range files {
		found, err := checkFile(file)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", file, err)
			failed = true
			continue
		}
		for _, r := range found {
			if r.warn {
				_, _ = fmt.Fprintf(stdout, "%s:%d: warning: uses %q, an expression this hook can't check\n", file, r.line, r.value)
				continue
			}
			r.path = file
			refs = append(refs, r)
		}
	}

	for _, r := range refs {
		others := otherVersions(refs, r)
		if len(others) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(stdout, "%s:%d: %s@%s also used at %s\n", r.path, r.line, r.action, r.version, strings.Join(others, ", "))
		failed = true
	}
	if !failed {
		return 0
	}
	_, _ = fmt.Fprintln(stderr, "Pin each action to one version across the repository, or put `# consistent-action-refs: allow` on a uses: line that has to differ.")
	return 1
}

// otherVersions returns, sorted, the versions other than r's that refs use r's
// action at. Action names are compared without regard to case, as GitHub
// does; versions are git refs, which are case-sensitive.
func otherVersions(refs []ref, r ref) []string {
	var others []string
	for _, o := range refs {
		if strings.EqualFold(o.action, r.action) && o.version != r.version && !slices.Contains(others, o.version) {
			others = append(others, o.version)
		}
	}
	slices.Sort(others)
	return others
}

func checkFile(file string) ([]ref, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return check(bytes.NewReader(data))
}

// check returns every remote `uses:` in one workflow or action metadata file,
// in file order: jobs.<id>.uses, jobs.<id>.steps[*].uses and runs.steps[*].uses.
func check(r io.Reader) ([]ref, error) {
	var doc yaml.Node
	if err := yaml.NewDecoder(r).Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, err
	}

	var refs []ref
	root := yamlnode.Root(&doc)
	_, jobs := yamlnode.Entry(root, "jobs")
	for _, job := range yamlnode.Pairs(jobs) {
		via := through(nil, job)
		_, uses := yamlnode.Entry(job, "uses")
		refs = appendRef(refs, uses, via)
		_, steps := yamlnode.Entry(job, "steps")
		refs = appendSteps(refs, steps, via)
	}
	_, runs := yamlnode.Entry(root, "runs")
	_, steps := yamlnode.Entry(runs, "steps")
	return appendSteps(refs, steps, through(nil, runs)), nil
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
func appendSteps(refs []ref, steps *yaml.Node, via []*yaml.Node) []ref {
	via = through(via, steps)
	list := yamlnode.Resolve(steps)
	if list == nil {
		return refs
	}
	for _, step := range list.Content {
		_, uses := yamlnode.Entry(step, "uses")
		refs = appendRef(refs, uses, through(via, step))
	}
	return refs
}

// appendRef appends the ref a `uses:` value names, unless it is exempt or has
// no version to compare. It is reported where it is used: the outermost alias
// it was reached through (a reused job's alias sits on the job's key line),
// else its own line. An allow marker on the value or on any of those aliases
// leaves it out.
func appendRef(refs []ref, uses *yaml.Node, via []*yaml.Node) []ref {
	if uses == nil {
		return refs
	}
	via = through(via, uses)
	value := yamlnode.Resolve(uses)
	if allowed(value) || slices.ContainsFunc(via, allowed) {
		return refs
	}
	at := value
	if len(via) > 0 {
		at = via[0]
	}
	if strings.Contains(value.Value, "${{") {
		return append(refs, ref{line: at.Line, value: value.Value, warn: true})
	}
	action, version, found := strings.Cut(value.Value, "@")
	if !found || isLocal(value.Value) {
		return refs
	}
	// A quoted value can carry what reads as a comment; a git ref has no
	// spaces, so it ends at the first one.
	version, _, _ = strings.Cut(strings.TrimSpace(version), " ")
	return append(refs, ref{line: at.Line, action: action, version: version})
}

// isLocal reports whether a uses value names something with no version of its
// own: an action or workflow in this repository, or a Docker image.
func isLocal(v string) bool {
	return strings.HasPrefix(v, "./") || strings.HasPrefix(v, "$/") || strings.HasPrefix(v, "docker://")
}

func allowed(n *yaml.Node) bool {
	return strings.Contains(n.LineComment, allowMarker)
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
