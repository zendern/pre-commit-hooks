package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/runson"
	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

const allowMarker = "no-latest-runners: allow"

// finding is one floating label, or with warn set one the hook can't check:
// where it is and what it is.
type finding struct {
	line  int
	job   string
	label string
	warn  bool
}

// run checks each workflow file in args and returns the exit code: 0 when
// every runner label is pinned or can't be checked, 1 when one floats or a file
// can't be read. A label set through an expression gets a warning, not a failure.
func run(args []string, stdout, stderr io.Writer) int {
	failed := false
	for _, path := range args {
		findings, err := checkFile(path)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		for _, f := range findings {
			if f.warn {
				_, _ = fmt.Fprintf(stdout, "%s:%d: warning: job %q runs on %q, an expression this hook can't check\n", path, f.line, f.job, f.label)
				continue
			}
			_, _ = fmt.Fprintf(stdout, "%s:%d: job %q runs on %q\n", path, f.line, f.job, f.label)
			failed = true
		}
	}
	if !failed {
		return 0
	}
	_, _ = fmt.Fprintln(stderr, "Pin runner labels to a version (e.g. ubuntu-24.04) instead of *-latest.")
	return 1
}

func checkFile(path string) ([]finding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return check(bytes.NewReader(data))
}

// check returns every floating runner label in one workflow file.
func check(r io.Reader) ([]finding, error) {
	root, err := yamlnode.Parse(r)
	if err != nil {
		return nil, err
	}

	var findings []finding
	_, jobs := yamlnode.Entry(root, "jobs")
	for name, job := range yamlnode.Pairs(jobs) {
		key, runsOn, labels := runson.Of(name, job)
		// The marker can sit on the runs-on line itself (where YAML attaches
		// it to the key or to a flow list), on a block-list item's line, or
		// on a reused job's `b: *a` line (where it attaches to the alias).
		if allowed(job) || allowed(key) || allowed(runsOn) {
			continue
		}
		for _, l := range labels {
			// A group name is not a label, so it can't float.
			if l.Group || allowed(l.Node) || allowed(l.At) {
				continue
			}
			expression := strings.Contains(l.Node.Value, "${{")
			if expression || isFloating(l.Node) {
				findings = append(findings, finding{line: l.At.Line, job: name.Value, label: l.Node.Value, warn: expression})
			}
		}
	}
	return findings, nil
}

func allowed(n *yaml.Node) bool {
	return n != nil && strings.Contains(n.LineComment, allowMarker)
}

// isFloating ignores case because GitHub's labels do.
func isFloating(label *yaml.Node) bool {
	return label.Kind == yaml.ScalarNode && strings.HasSuffix(strings.ToLower(label.Value), "-latest")
}
