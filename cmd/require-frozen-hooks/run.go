package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/allow"
	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// hook is this hook's name, which its allow marker starts with.
const hook = "require-frozen-hooks"

var (
	// fullSHA matches a whole commit SHA, SHA-1 or SHA-256. A shortened one can
	// become ambiguous, or be the name of a tag.
	fullSHA = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	// frozenComment matches the comment `autoupdate --freeze` writes. Renovate
	// reads the tag from it to bump the SHA.
	frozenComment = regexp.MustCompile(`^#\s*frozen:\s*\S`)
)

// noRev are the repo values that aren't a repository to clone, so have no rev.
var noRev = []string{"local", "meta", "builtin"}

// finding is one problem, and the line it is on.
type finding struct {
	line int
	text string
}

// run checks each pre-commit config in args and returns the exit code: 0 when
// every remote repo is frozen, 1 when one is not, a file can't be read or an
// allow marker exempts nothing.
func run(args []string, stdout, stderr io.Writer) int {
	failed, unneeded := false, false
	for _, path := range args {
		findings, markers, err := checkFile(path)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		for _, f := range findings {
			_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", path, f.line, f.text)
		}
		if len(findings) > 0 {
			_, _ = fmt.Fprintln(stderr, "Freeze each rev with `prek autoupdate --freeze` or `pre-commit autoupdate --freeze` (both also update it), or put `# require-frozen-hooks: allow` on a rev line that has to stay as it is.")
			failed = true
		}
		for _, n := range markers.Unused() {
			_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", path, n.Line, allow.Message(hook))
			unneeded = true
		}
	}
	if unneeded {
		_, _ = fmt.Fprintln(stderr, allow.Hint)
	}
	if failed || unneeded {
		return 1
	}
	return 0
}

func checkFile(path string) ([]finding, *allow.Markers, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return check(bytes.NewReader(data))
}

// check returns a finding for each remote repo in a pre-commit config that
// isn't frozen, in file order, and the file's allow markers.
func check(r io.Reader) ([]finding, *allow.Markers, error) {
	markers := allow.New(hook)
	root, err := yamlnode.Parse(r)
	if err != nil {
		return nil, nil, err
	}
	_, repos := yamlnode.Entry(root, "repos")
	repos = yamlnode.Resolve(repos)
	if repos == nil || repos.Kind != yaml.SequenceNode {
		return nil, markers, nil
	}
	var findings []finding
	for _, entry := range repos.Content {
		_, repo := yamlnode.Entry(entry, "repo")
		repo = yamlnode.Resolve(repo)
		if repo == nil || slices.Contains(noRev, repo.Value) {
			continue
		}
		_, rev := yamlnode.Entry(entry, "rev")
		if rev == nil {
			findings = append(findings, finding{repo.Line, fmt.Sprintf("%s has no rev", repo.Value)})
			continue
		}
		// An aliased rev can carry its comment on the alias or on the anchor.
		value := yamlnode.Resolve(rev)
		markers.Note(rev, value)
		problem := problemWith(rev, value)
		if problem == "" || markers.Exempt(rev, value) {
			continue
		}
		findings = append(findings, finding{rev.Line, repo.Value + " " + problem})
	}
	return findings, markers, nil
}

// problemWith says why a rev isn't frozen, or returns "" when it is. value is
// rev with an alias followed.
func problemWith(rev, value *yaml.Node) string {
	if !fullSHA.MatchString(value.Value) {
		return fmt.Sprintf("rev %q is not a full commit SHA", value.Value)
	}
	if !frozenComment.MatchString(rev.LineComment) && !frozenComment.MatchString(value.LineComment) {
		return "rev has no \"# frozen: <tag>\" comment"
	}
	return ""
}
