package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/allow"
	"github.com/zendern/pre-commit-hooks/internal/runson"
	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// hook is this hook's name, which its allow marker starts with.
const hook = "allowed-runners"

// policy is the --allow list: the names as given, for the hint, and the set
// they are looked up in, lowercased because GitHub's labels ignore case.
type policy struct {
	names []string
	set   map[string]bool
}

// add takes one --allow value, a comma-separated list. Blank and repeated
// names are dropped.
func (p *policy) add(v string) {
	for name := range strings.SplitSeq(v, ",") {
		name = strings.TrimSpace(name)
		if name == "" || p.set[strings.ToLower(name)] {
			continue
		}
		p.set[strings.ToLower(name)] = true
		p.names = append(p.names, name)
	}
}

func (p policy) allows(name string) bool {
	return p.set[strings.ToLower(name)]
}

// finding is one label or group the allow list doesn't have, or with warn set
// one the hook can't check: where it is and what it is. With unused set it is
// an allow marker that exempts nothing.
type finding struct {
	line   int
	job    string
	label  string
	group  bool
	warn   bool
	unused bool
}

// describe is what a job runs on, as a finding names it.
func (f finding) describe() string {
	if f.group {
		return fmt.Sprintf("job %q runs on group %q", f.job, f.label)
	}
	return fmt.Sprintf("job %q runs on %q", f.job, f.label)
}

// run checks each workflow file in args and returns the exit code: 0 when
// every runner label and group is allowed or can't be checked, 1 when one isn't
// allowed, a file can't be read or an allow marker exempts nothing, 2 for a
// missing or bad flag. A label set through an expression gets a warning, not a
// failure.
func run(args []string, stdout, stderr io.Writer) int {
	p := policy{set: map[string]bool{}}
	flags := flag.NewFlagSet("allowed-runners", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Func("allow", "comma-separated runner labels and group names jobs may run on", func(v string) error {
		p.add(v)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if len(p.names) == 0 {
		_, _ = fmt.Fprintln(stderr, "--allow is required: a comma-separated list of runner labels")
		return 2
	}

	failed, unneeded := false, false
	for _, path := range flags.Args() {
		findings, err := checkFile(path, p)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		for _, f := range findings {
			if f.unused {
				_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", path, f.line, allow.Message(hook))
				unneeded = true
				continue
			}
			if f.warn {
				_, _ = fmt.Fprintf(stdout, "%s:%d: warning: %s, an expression this hook can't check\n", path, f.line, f.describe())
				continue
			}
			kind := "label"
			if f.group {
				kind = "group"
			}
			_, _ = fmt.Fprintf(stdout, "%s:%d: %s, not an allowed %s\n", path, f.line, f.describe(), kind)
			failed = true
		}
	}
	if failed {
		_, _ = fmt.Fprintf(stderr, "Allowed runners: %s. Use one of them, add the label to --allow, or put `# allowed-runners: allow` on the runs-on line of a job that has to run elsewhere.\n", strings.Join(p.names, ", "))
	}
	if unneeded {
		_, _ = fmt.Fprintln(stderr, allow.Hint)
	}
	if failed || unneeded {
		return 1
	}
	return 0
}

func checkFile(path string, p policy) ([]finding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return check(bytes.NewReader(data), p)
}

// check returns every runner label and group in one workflow file that the
// allow list doesn't have.
func check(r io.Reader, p policy) ([]finding, error) {
	root, err := yamlnode.Parse(r)
	if err != nil {
		return nil, err
	}

	m := allow.New(hook)
	var findings []finding
	_, jobs := yamlnode.Entry(root, "jobs")
	for name, job := range yamlnode.Pairs(jobs) {
		key, runsOn, labels := runson.Of(name, job)
		// The marker can sit on the runs-on line itself (where YAML attaches
		// it to the key or to a flow list), on a block-list item's line, or
		// on a reused job's `b: *a` line (where it attaches to the alias).
		onJob := []*yaml.Node{job, key, runsOn}
		m.Note(onJob...)
		for _, l := range labels {
			m.Note(l.Node, l.At)
			expression := strings.Contains(l.Node.Value, "${{")
			if !expression && p.allows(l.Node.Value) {
				continue
			}
			if !m.Exempt(slices.Concat(onJob, []*yaml.Node{l.Node, l.At})...) {
				findings = append(findings, finding{line: l.At.Line, job: name.Value, label: l.Node.Value, group: l.Group, warn: expression})
			}
		}
	}
	for _, n := range m.Unused() {
		findings = append(findings, finding{line: n.Line, unused: true})
	}
	return findings, nil
}
