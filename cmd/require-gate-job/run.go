package main

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/allow"
	"github.com/zendern/pre-commit-hooks/internal/flaglist"
	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// hook is this hook's name, which its allow marker starts with.
const hook = "require-gate-job"

// policy is what the flags ask for: the gate job's name, and the jobs that
// must run after it.
type policy struct {
	gate  string
	after []string
}

// finding is one problem with a workflow's gate, or with warn set one the hook
// can't check, which doesn't fail the hook. With unused set it is an allow
// marker that exempts nothing.
type finding struct {
	line   int
	text   string
	warn   bool
	unused bool
}

// run checks each workflow file in args and returns the exit code: 0 when every
// pull request workflow's gate needs the jobs it should, 1 when one does not, a
// file can't be read or an allow marker exempts nothing, 2 for a bad or missing
// flag.
func run(args []string, stdout, stderr io.Writer) int {
	var p policy
	flags := flag.NewFlagSet("require-gate-job", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&p.gate, "job", "", "the gate job's name (required)")
	flags.Func("after-gate", "comma-separated jobs that must list the gate in their needs", flaglist.Append(&p.after))
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if p.gate == "" {
		_, _ = fmt.Fprintln(stderr, "--job is required: the name of the gate job")
		return 2
	}
	if slices.Contains(p.after, p.gate) {
		_, _ = fmt.Fprintf(stderr, "--after-gate can't name the gate job %q\n", p.gate)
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
				_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", path, f.line, f.text)
				unneeded = true
				continue
			}
			if f.warn {
				_, _ = fmt.Fprintf(stdout, "%s:%d: warning: %s\n", path, f.line, f.text)
				continue
			}
			_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", path, f.line, f.text)
			failed = true
		}
	}
	if failed {
		_, _ = fmt.Fprintln(stderr, "A job left out of the gate's needs never blocks a merge: the ruleset waits only for the gate.")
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

// check returns every problem with the gate of one workflow file, which is
// checked only when pull requests trigger it.
func check(r io.Reader, p policy) ([]finding, error) {
	root, err := yamlnode.Parse(r)
	if err != nil {
		return nil, err
	}

	if _, on := yamlnode.Entry(root, "on"); !prTriggered(on) {
		return nil, nil
	}
	jobsKey, jobs := yamlnode.Entry(root, "jobs")
	w := parseJobs(jobs)
	gate := w.jobs[p.gate]
	if gate == nil {
		line := 1
		if jobsKey != nil {
			line = jobsKey.Line
		}
		return []finding{{line: line, text: fmt.Sprintf("no %q gate job", p.gate)}}, nil
	}

	m := allow.New(hook)
	var findings []finding
	for _, name := range w.order {
		j := w.jobs[name]
		// A marker on the gate exempts nothing: the gate is never left out.
		m.Note(j.key, j.value)
		if name == p.gate {
			if !runsAlways(j.value) {
				findings = append(findings, finding{line: j.key.Line, text: fmt.Sprintf(
					"gate %q does not run when a needed job fails; add if: always() or !cancelled()", name)})
			}
			if j.expression != nil {
				findings = append(findings, j.expressionWarning())
			}
			continue
		}
		for _, f := range w.checkJob(j, gate, p) {
			if !m.Exempt(j.key, j.value) {
				findings = append(findings, f)
			}
		}
	}
	for _, n := range m.Unused() {
		findings = append(findings, finding{line: n.Line, text: allow.Message(hook), unused: true})
	}
	return findings, nil
}

// checkJob returns what is wrong with how one job other than the gate relates
// to it, as if the job had no allow marker.
func (w workflow) checkJob(j, gate *job, p policy) []finding {
	name := j.key.Value
	if slices.Contains(p.after, name) {
		return checkAfterGate(j, p.gate)
	}
	// With an expression in the gate's needs, any job may be in it.
	if gate.expression != nil || slices.Contains(gate.needs, name) {
		return nil
	}
	waits, unknown := w.waitsFor(name, p.gate, map[string]bool{})
	if waits {
		return nil
	}
	if unknown {
		return []finding{{line: j.key.Line, warn: true, text: fmt.Sprintf(
			"job %q is not in %q needs, but may wait for it through an expression this hook can't check", name, p.gate)}}
	}
	return []finding{{line: j.key.Line, text: fmt.Sprintf("job %q is not in %q needs", name, p.gate)}}
}

// checkAfterGate reports a job that must run after the gate but doesn't need it.
func checkAfterGate(j *job, gate string) []finding {
	if slices.Contains(j.needs, gate) {
		return nil
	}
	if j.expression != nil {
		return []finding{j.expressionWarning()}
	}
	return []finding{{line: j.key.Line, text: fmt.Sprintf("job %q does not wait for %q", j.key.Value, gate)}}
}

// prTriggered reports whether a workflow's on: value, in any of its forms (an
// event, a list of events, or a mapping of events to their settings), names
// pull_request or pull_request_target.
func prTriggered(on *yaml.Node) bool {
	on = yamlnode.Resolve(on)
	if on == nil {
		return false
	}
	var events []*yaml.Node
	switch on.Kind {
	case yaml.ScalarNode:
		events = []*yaml.Node{on}
	case yaml.SequenceNode:
		events = on.Content
	default: // a mapping of events to their settings
		for k := range yamlnode.Pairs(on) {
			events = append(events, k)
		}
	}
	return slices.ContainsFunc(events, func(e *yaml.Node) bool {
		e = yamlnode.Resolve(e)
		return e.Value == "pull_request" || e.Value == "pull_request_target"
	})
}

// runsAlways reports whether a job's if: contains always() or !cancelled(),
// spaces ignored, so the job runs even when a job it needs failed or was
// skipped.
func runsAlways(job *yaml.Node) bool {
	_, v := yamlnode.Entry(job, "if")
	v = yamlnode.Resolve(v)
	if v == nil {
		return false
	}
	s := strings.Join(strings.Fields(v.Value), "")
	return strings.Contains(s, "always()") || strings.Contains(s, "!cancelled()")
}

// job is one job of a workflow and the jobs it needs.
type job struct {
	key   *yaml.Node // the job's key, where findings about it are reported
	value *yaml.Node // the job's mapping as written, alias or not
	needs []string   // the job names its needs lists
	// expression is the first needs entry set through an expression, or nil.
	expression *ref
}

// expressionWarning is the warning for a job whose needs the hook can't read.
func (j *job) expressionWarning() finding {
	return finding{line: j.expression.at.Line, warn: true, text: fmt.Sprintf(
		"job %q needs %q, an expression this hook can't check", j.key.Value, j.expression.node.Value)}
}

// workflow holds a workflow's jobs, by name and in file order.
type workflow struct {
	order []string
	jobs  map[string]*job
}

func parseJobs(jobs *yaml.Node) workflow {
	w := workflow{jobs: map[string]*job{}}
	for name, value := range yamlnode.Pairs(jobs) {
		if yamlnode.Resolve(value).Kind != yaml.MappingNode {
			continue
		}
		// A job reused whole (`b: *a`) is reported at its own key.
		var at *yaml.Node
		if value.Kind == yaml.AliasNode {
			at = name
		}
		j := &job{key: name, value: value}
		_, needs := yamlnode.Entry(value, "needs")
		for _, r := range refs(needs, at) {
			if strings.Contains(r.node.Value, "${{") {
				j.expression = cmp.Or(j.expression, &r)
				continue
			}
			j.needs = append(j.needs, r.node.Value)
		}
		w.order = append(w.order, name.Value)
		w.jobs[name.Value] = j
	}
	return w
}

// waitsFor reports whether a job needs the gate, directly or through the jobs
// it needs, and, when it doesn't, whether an expression in one of those needs
// leaves that unknown. seen holds the jobs already walked, so a cycle ends.
func (w workflow) waitsFor(name, gate string, seen map[string]bool) (waits, unknown bool) {
	j := w.jobs[name]
	if j == nil || seen[name] {
		return false, false
	}
	seen[name] = true
	unknown = j.expression != nil
	for _, n := range j.needs {
		if n == gate {
			return true, false
		}
		waits, u := w.waitsFor(n, gate, seen)
		if waits {
			return true, false
		}
		unknown = unknown || u
	}
	return false, unknown
}

// ref is one needs entry, after aliases are followed, and the node a finding
// about it is reported at: the outermost alias it was reached through, a reused
// job's key included, else the entry itself.
type ref struct {
	node *yaml.Node
	at   *yaml.Node
}

// refs flattens a needs value, a job name or a list of them, into its entries.
// at is the outermost alias already passed through, or nil.
func refs(needs, at *yaml.Node) []ref {
	if needs == nil {
		return nil
	}
	switch needs.Kind {
	case yaml.AliasNode:
		return refs(needs.Alias, cmp.Or(at, needs))
	case yaml.SequenceNode:
		var all []ref
		for _, item := range needs.Content {
			all = append(all, refs(item, at)...)
		}
		return all
	default:
		return []ref{{node: needs, at: cmp.Or(at, needs)}}
	}
}
