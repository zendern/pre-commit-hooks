package main

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/allow"
	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// hook is this hook's name, which its allow marker starts with.
const hook = "require-timeouts"

// finding is one job or step with no timeout (step is empty for a job), or,
// when stepTimeout is set, a step whose timeout is not below its job's, or, when
// expression is set, a timeout the hook can't check, which is only a warning.
// With unused set it is an allow marker that exempts nothing.
type finding struct {
	line        int
	job         string
	step        string
	stepTimeout float64
	jobTimeout  float64
	expression  string
	unused      bool
}

// run checks each workflow file in args and returns the exit code: 0 when every
// job (and with --steps every step) has a timeout, 1 when one does not, a file
// can't be read or an allow marker exempts nothing, 2 for a bad flag.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("require-timeouts", flag.ContinueOnError)
	flags.SetOutput(stderr)
	steps := flags.Bool("steps", false, "also require timeout-minutes on every step")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	failed, unneeded := false, false
	for _, path := range flags.Args() {
		findings, err := checkFile(path, *steps)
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
			_, _ = fmt.Fprintln(stdout, describe(path, f))
			if f.expression == "" {
				failed = true
			}
		}
	}
	if failed {
		_, _ = fmt.Fprintln(stderr, "Set timeout-minutes so a hung run is cancelled before GitHub's 6-hour default.")
		if *steps {
			_, _ = fmt.Fprintln(stderr, "Keep each step's timeout-minutes below its job's, or the job is cancelled first.")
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

// describe is the one-line report for a finding.
func describe(path string, f finding) string {
	if f.expression != "" && f.step == "" {
		return fmt.Sprintf("%s:%d: warning: job %q timeout-minutes %q is an expression this hook can't check",
			path, f.line, f.job, f.expression)
	}
	if f.expression != "" {
		return fmt.Sprintf("%s:%d: warning: step %s in job %q timeout-minutes %q is an expression this hook can't check",
			path, f.line, f.step, f.job, f.expression)
	}
	if f.stepTimeout != 0 {
		return fmt.Sprintf("%s:%d: step %s timeout-minutes %g is not below job %q timeout-minutes %g",
			path, f.line, f.step, f.stepTimeout, f.job, f.jobTimeout)
	}
	if f.step == "" {
		return fmt.Sprintf("%s:%d: job %q has no timeout-minutes", path, f.line, f.job)
	}
	return fmt.Sprintf("%s:%d: step %s in job %q has no timeout-minutes", path, f.line, f.step, f.job)
}

func checkFile(path string, steps bool) ([]finding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return check(bytes.NewReader(data), steps)
}

// check returns every job, and with steps every step, that has no timeout in
// one workflow file.
func check(r io.Reader, steps bool) ([]finding, error) {
	root, err := yamlnode.Parse(r)
	if err != nil {
		return nil, err
	}

	m := allow.New(hook)
	var findings []finding
	_, jobs := yamlnode.Entry(root, "jobs")
	for name, job := range yamlnode.Pairs(jobs) {
		// Aliases are followed, and a finding is reported where the value is
		// used: the job's key for a job reused whole (`b: *a`), else the
		// outermost alias passed through. An allow marker on the anchored job
		// or step covers every use, one on an alias that use only. A marker on
		// a job covers its steps too.
		onJob := []*yaml.Node{name, job}
		m.Note(onJob...)
		if yamlnode.Resolve(job).Kind != yaml.MappingNode {
			continue
		}
		if _, uses := yamlnode.Entry(job, "uses"); uses != nil {
			continue
		}
		var jobFindings []finding
		if !hasTimeout(job) {
			jobFindings = append(jobFindings, finding{line: name.Line, job: name.Value})
		}
		if e := timeoutExpression(job); e != "" {
			jobFindings = append(jobFindings, finding{line: name.Line, job: name.Value, expression: e})
		}
		for _, f := range jobFindings {
			if !m.Exempt(onJob...) {
				findings = append(findings, f)
			}
		}

		var at *yaml.Node
		if job.Kind == yaml.AliasNode {
			at = name
		}
		_, list := yamlnode.Entry(job, "steps")
		if list != nil && list.Kind == yaml.AliasNode {
			at = cmp.Or(at, list)
		}
		list = yamlnode.Resolve(list)
		if list == nil || list.Kind != yaml.SequenceNode {
			continue
		}
		jobTimeout, jobLiteral := literalTimeout(job)
		for i, item := range list.Content {
			step := yamlnode.Resolve(item)
			// Without --steps no step is checked, so no step marker is needed.
			onStep := stepMarkers(item, step)
			m.Note(onStep...)
			if !steps || step.Kind != yaml.MappingNode {
				continue
			}
			f, found := checkStep(step, stepLabel(step, i), jobTimeout, jobLiteral)
			if found && !m.Exempt(slices.Concat(onJob, onStep)...) {
				f.line, f.job = cmp.Or(at, item).Line, name.Value
				findings = append(findings, f)
			}
		}
	}
	for _, n := range m.Unused() {
		findings = append(findings, finding{line: n.Line, unused: true})
	}
	return findings, nil
}

// checkStep returns what is wrong with one step's timeout, if anything: there
// is none, it is an expression, or it is not below its job's literal one.
func checkStep(step *yaml.Node, label string, jobTimeout float64, jobLiteral bool) (finding, bool) {
	if !hasTimeout(step) {
		return finding{step: label}, true
	}
	if e := timeoutExpression(step); e != "" {
		return finding{step: label, expression: e}, true
	}
	if stepTimeout, ok := literalTimeout(step); ok && jobLiteral && jobTimeout > 0 && stepTimeout >= jobTimeout {
		return finding{step: label, stepTimeout: stepTimeout, jobTimeout: jobTimeout}, true
	}
	return finding{}, false
}

// hasTimeout reports whether a job or step sets timeout-minutes to something
// other than null.
func hasTimeout(m *yaml.Node) bool {
	_, v := yamlnode.Entry(m, "timeout-minutes")
	v = yamlnode.Resolve(v)
	return v != nil && v.Tag != "!!null"
}

// timeoutExpression returns a job's or step's timeout-minutes when it is set
// through an expression, else "".
func timeoutExpression(m *yaml.Node) string {
	_, v := yamlnode.Entry(m, "timeout-minutes")
	v = yamlnode.Resolve(v)
	if v == nil || !strings.Contains(v.Value, "${{") {
		return ""
	}
	return v.Value
}

// literalTimeout returns a job's or step's timeout-minutes when it is a plain
// number, not an expression.
func literalTimeout(m *yaml.Node) (float64, bool) {
	_, v := yamlnode.Entry(m, "timeout-minutes")
	v = yamlnode.Resolve(v)
	if v == nil || (v.Tag != "!!int" && v.Tag != "!!float") {
		return 0, false
	}
	n, err := strconv.ParseFloat(v.Value, 64)
	return n, err == nil
}

// stepMarkers are the nodes a step's allow marker can sit on: the list item as
// written (an alias, for a reused step), and the step's first line, where YAML
// attaches it to the step, its first key, or that key's value.
func stepMarkers(item, step *yaml.Node) []*yaml.Node {
	nodes := []*yaml.Node{item, step}
	for k, v := range yamlnode.Pairs(step) {
		return append(nodes, k, v)
	}
	return nodes
}

// stepLabel names a step for output: its name, id or uses, else its 1-based
// position in the job.
func stepLabel(step *yaml.Node, i int) string {
	for _, key := range []string{"name", "id", "uses"} {
		if _, v := yamlnode.Entry(step, key); v != nil && v.Value != "" {
			return fmt.Sprintf("%q", v.Value)
		}
	}
	return fmt.Sprintf("#%d", i+1)
}
