package main

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

const allowMarker = "allowed-runners: allow"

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
// one the hook can't check: where it is and what it is.
type finding struct {
	line  int
	job   string
	label string
	group bool
	warn  bool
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
// allowed or a file can't be read, 2 for a missing or bad flag. A label set
// through an expression gets a warning, not a failure.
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

	failed := false
	for _, path := range flags.Args() {
		findings, err := checkFile(path, p)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		for _, f := range findings {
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
	if !failed {
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "Allowed runners: %s. Use one of them, add the label to --allow, or put `# allowed-runners: allow` on the runs-on line of a job that has to run elsewhere.\n", strings.Join(p.names, ", "))
	return 1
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
	var doc yaml.Node
	if err := yaml.NewDecoder(r).Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, err
	}

	var findings []finding
	_, jobs := yamlnode.Entry(yamlnode.Root(&doc), "jobs")
	for name, job := range yamlnode.Pairs(jobs) {
		// A job reused whole (`b: *a`) is reported at its own key.
		var at *yaml.Node
		if job.Kind == yaml.AliasNode {
			at = name
		}
		// A job that calls a reusable workflow has no runs-on, so it has no
		// labels.
		key, runsOn := yamlnode.Entry(job, "runs-on")
		// The marker can sit on the runs-on line itself (where YAML attaches
		// it to the key or to a flow list), on a block-list item's line, or
		// on a reused job's `b: *a` line (where it attaches to the alias).
		if allowed(job) || allowed(key) || allowed(runsOn) {
			continue
		}
		for _, l := range labels(runsOn, at) {
			if allowed(l.node) || allowed(l.at) {
				continue
			}
			expression := strings.Contains(l.node.Value, "${{")
			if expression || !p.allows(l.node.Value) {
				findings = append(findings, finding{line: l.at.Line, job: name.Value, label: l.node.Value, group: l.group, warn: expression})
			}
		}
	}
	return findings, nil
}

// label is one runner label or group name, after aliases are followed, and the
// node a finding about it is reported at: the outermost alias it was reached
// through, a reused job's key included, else the label itself. An allow marker
// on either counts: one on the anchored label covers every use, one on an alias
// that use only.
type label struct {
	node  *yaml.Node
	at    *yaml.Node
	group bool
}

func allowed(n *yaml.Node) bool {
	return n != nil && strings.Contains(n.LineComment, allowMarker)
}

// labels flattens a runs-on value into its group name, if any, and its labels.
// at is the outermost alias already passed through, or nil.
func labels(runsOn, at *yaml.Node) []label {
	if runsOn == nil {
		return nil
	}
	switch runsOn.Kind {
	case yaml.AliasNode:
		return labels(runsOn.Alias, cmp.Or(at, runsOn))
	case yaml.ScalarNode:
		return []label{{node: runsOn, at: cmp.Or(at, runsOn)}}
	case yaml.SequenceNode:
		var all []label
		for _, item := range runsOn.Content {
			all = append(all, labels(item, at)...)
		}
		return all
	default: // a {group, labels} mapping
		_, g := yamlnode.Entry(runsOn, "group")
		groups := labels(g, at)
		for i := range groups {
			groups[i].group = true
		}
		_, l := yamlnode.Entry(runsOn, "labels")
		return append(groups, labels(l, at)...)
	}
}
