package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

const (
	allowHint = "Remove each allow marker that is not needed: the line passes without it, and a marker left in place would hide a later problem there.\n"
	unneeded  = `"# require-gate-job: allow" is not needed`
)

const hint = "A job left out of the gate's needs never blocks a merge: the ruleset waits only for the gate.\n"

func TestRunClean(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--job=ci", filepath.Join("testdata", "clean.yml")}, &stdout, &stderr)

	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}

func TestRunNoFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--job=ci"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
}

func TestRunFindings(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join("testdata", "missing-needs.yml")
	after := filepath.Join("testdata", "after-gate.yml")

	code := run([]string{"--job", "ci", "--after-gate= release , ,publish", "--after-gate=dynamic", missing, after}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := missing + `:5: job "test" is not in "ci" needs` + "\n" +
		missing + `:11: job "build" is not in "ci" needs` + "\n" +
		after + `:12: job "publish" does not wait for "ci"` + "\n" +
		after + `:15: job "docs" is not in "ci" needs` + "\n" +
		after + `:21: warning: job "dynamic" needs "${{ fromJSON(vars.NEEDS) }}", an expression this hook can't check` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunGateIfAndMissingGate(t *testing.T) {
	var stdout, stderr bytes.Buffer
	noIf := filepath.Join("testdata", "gate-if.yml")
	noGate := filepath.Join("testdata", "no-jobs.yml")

	code := run([]string{"--job=no-if", noIf, noGate}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), noIf+`:3: gate "no-if" does not run when a needed job fails; add if: always() or !cancelled()`+"\n") {
		t.Errorf("stdout %q, want the gate's if finding", stdout.String())
	}
	if !strings.HasSuffix(stdout.String(), noGate+`:1: no "no-if" gate job`+"\n") {
		t.Errorf("stdout %q, want the missing gate last", stdout.String())
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunWarningsOnly(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "gate-needs-expression.yml")

	code := run([]string{"--job=ci", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
	want := path + `:7: warning: job "ci" needs "${{ fromJSON(vars.MORE) }}", an expression this hook can't check` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "" {
		t.Errorf("stderr %q, want none", stderr.String())
	}
}

func TestRunWarningThenFinding(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "job-needs-expression.yml")

	code := run([]string{"--job=ci", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:9: warning: job "dynamic" is not in "ci" needs, but may wait for it through an expression this hook can't check` + "\n" +
		path + `:12: warning: job "after-dynamic" is not in "ci" needs, but may wait for it through an expression this hook can't check` + "\n" +
		path + `:15: job "plain" is not in "ci" needs` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunUnneededAllow(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "unneeded-allow.yml")

	code := run([]string{"--job=ci", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if want := path + ":3: " + unneeded + "\n" + path + ":7: " + unneeded + "\n" + path + ":10: " + unneeded + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), allowHint)
	}
}

func TestRunUnneededAllowAndMissing(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "unneeded-and-missing.yml")

	code := run([]string{"--job=ci", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:3: job "test" is not in "ci" needs` + "\n" + path + ":5: " + unneeded + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint+allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint+allowHint)
	}
}

func TestRunMissingFileStillChecksTheRest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join("testdata", "missing.yml")
	noGate := filepath.Join("testdata", "no-gate.yml")

	code := run([]string{"--job=ci", missing, noGate}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if !strings.HasPrefix(stderr.String(), missing+": open ") || !strings.HasSuffix(stderr.String(), hint) {
		t.Errorf("stderr %q, want the open error, then the hint", stderr.String())
	}
	if want := noGate + `:2: no "ci" gate job` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunMissingFileAlone(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--job=ci", filepath.Join("testdata", "missing.yml")}, &stdout, &stderr); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
}

func TestRunBadFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string // in stderr
	}{
		{"missing job", nil, "--job is required"},
		{"empty job", []string{"--job="}, "--job is required"},
		{"gate after itself", []string{"--job=ci", "--after-gate=release,ci"}, `--after-gate can't name the gate job "ci"`},
		{"unknown flag", []string{"--bogus"}, "flag provided but not defined: -bogus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			if code := run(tt.args, &stdout, &stderr); code != 2 {
				t.Fatalf("code %d, want 2", code)
			}
			if !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("stderr %q, want it to contain %q", stderr.String(), tt.want)
			}
			if stdout.String() != "" {
				t.Errorf("stdout %q, want none", stdout.String())
			}
		})
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		file  string // in testdata/
		after []string
		// "line text", with "warn " in front of a warning.
		want []string
	}{
		{"clean.yml", nil, nil},
		{"push-only.yml", nil, nil},
		{"no-on.yml", nil, nil},
		{"empty.yml", nil, nil},
		{"comment-only.yml", nil, nil},
		{"no-jobs.yml", nil, []string{`1 no "ci" gate job`}},
		{"no-gate.yml", nil, []string{`2 no "ci" gate job`}},
		{"missing-needs.yml", nil, []string{`5 job "test" is not in "ci" needs`, `11 job "build" is not in "ci" needs`}},
		// Jobs that wait for the gate, directly or through other jobs, can't be
		// in its needs. A needs entry naming no job is left to actionlint.
		{"dependents.yml", nil, []string{`18 job "stray" is not in "ci" needs`}},
		{"cycle.yml", nil, []string{`12 job "d" is not in "ci" needs`, `15 job "e" is not in "ci" needs`}},
		{"allow-marker.yml", nil, nil},
		// A marker that exempts nothing is reported: lint is in the gate's
		// needs, deploy waits for the gate, and a marker on the gate itself
		// never exempts anything. bench's is used.
		{"unneeded-allow.yml", nil, []string{`3 ` + unneeded, `7 ` + unneeded, `10 ` + unneeded}},
		{"unneeded-allow.yml", []string{"deploy"}, []string{`3 ` + unneeded, `7 ` + unneeded, `10 ` + unneeded}},
		{"after-gate.yml", nil, []string{
			`12 job "publish" is not in "ci" needs`,
			`15 job "docs" is not in "ci" needs`,
			`warn 19 job "dynamic" is not in "ci" needs, but may wait for it through an expression this hook can't check`,
		}},
		{"non-mapping-job.yml", nil, nil},
		{"after-gate.yml", []string{"release", "publish", "preview", "dynamic", "mixed", "absent"}, []string{
			`12 job "publish" does not wait for "ci"`,
			`15 job "docs" is not in "ci" needs`,
			`warn 21 job "dynamic" needs "${{ fromJSON(vars.NEEDS) }}", an expression this hook can't check`,
		}},
		{"gate-needs-expression.yml", nil, []string{
			`warn 7 job "ci" needs "${{ fromJSON(vars.MORE) }}", an expression this hook can't check`,
		}},
		{"job-needs-expression.yml", nil, []string{
			`warn 9 job "dynamic" is not in "ci" needs, but may wait for it through an expression this hook can't check`,
			`warn 12 job "after-dynamic" is not in "ci" needs, but may wait for it through an expression this hook can't check`,
			`15 job "plain" is not in "ci" needs`,
		}},
		// Aliases are followed and reported where they are used: the alias's
		// line, or the job's key for a job reused whole.
		{"alias.yml", nil, []string{`warn 16 job "ci" needs "${{ vars.MORE }}", an expression this hook can't check`}},
		{"alias.yml", []string{"dyn", "alt-dyn"}, []string{
			`warn 9 job "dyn" needs "${{ vars.MORE }}", an expression this hook can't check`,
			`warn 10 job "alt-dyn" needs "${{ vars.MORE }}", an expression this hook can't check`,
			`warn 16 job "ci" needs "${{ vars.MORE }}", an expression this hook can't check`,
		}},
		{"alias-needs.yml", nil, []string{`15 job "ci-copy" is not in "ci" needs`, `18 job "alt-build" is not in "ci" needs`}},
		{"alias-needs.yml", []string{"test", "alt-build"}, []string{
			`15 job "ci-copy" is not in "ci" needs`,
			`18 job "alt-build" does not wait for "ci"`,
		}},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s after=%v", tt.file, tt.after), func(t *testing.T) {
			findings, err := checkFile(filepath.Join("testdata", tt.file), policy{gate: "ci", after: tt.after})
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			var got []string
			for _, f := range findings {
				g := fmt.Sprint(f.line, " ", f.text)
				if f.warn {
					g = "warn " + g
				}
				got = append(got, g)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckTriggers(t *testing.T) {
	tests := []struct {
		on   string
		want bool
	}{
		{"pull_request", true},
		{"pull_request_target", true},
		{"push", false},
		{"[push, pull_request_target]", true},
		{"[push, workflow_dispatch]", false},
		{"{push: {}, pull_request: {types: [opened]}}", true},
		{"{push: {}, workflow_call: {}}", false},
		{"[]", false},
	}
	for _, tt := range tests {
		t.Run(tt.on, func(t *testing.T) {
			src := "on: " + tt.on + "\njobs:\n  lint:\n    runs-on: ubuntu-24.04\n"
			findings, err := check(strings.NewReader(src), policy{gate: "ci"})
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			if got := len(findings) > 0; got != tt.want {
				t.Errorf("checked %t, want %t (findings %v)", got, tt.want, findings)
			}
		})
	}
}

func TestRunsAlways(t *testing.T) {
	want := map[string]bool{
		"no-if":                false,
		"success":              false,
		"cancelled":            false,
		"spaced-always":        true,
		"spaced-not-cancelled": true,
		"aliased":              true,
		"aliased-use":          true,
	}
	var doc yaml.Node
	data, err := os.ReadFile(filepath.Join("testdata", "gate-if.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	_, jobs := yamlnode.Entry(yamlnode.Root(&doc), "jobs")
	seen := 0
	for name, job := range yamlnode.Pairs(jobs) {
		seen++
		if got := runsAlways(job); got != want[name.Value] {
			t.Errorf("job %q: runsAlways %t, want %t", name.Value, got, want[name.Value])
		}
	}
	if seen != len(want) {
		t.Errorf("checked %d jobs, want %d", seen, len(want))
	}
}

func TestCheckInvalidYAML(t *testing.T) {
	if _, err := check(strings.NewReader("on: [unclosed"), policy{gate: "ci"}); err == nil {
		t.Fatal("want an error for invalid YAML")
	}
}
