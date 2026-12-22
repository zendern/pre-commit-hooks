package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	allowHint       = "Remove each allow marker that is not needed: the line passes without it, and a marker left in place would hide a later problem there.\n"
	unneeded        = `"# workflow-defaults: allow" is not needed`
	permissionsHint = "Set top-level permissions: {} so each job grants its token only the scopes it needs.\n"
	concurrencyHint = "Set top-level concurrency with cancel-in-progress: true so a new push cancels the pull request's run that is still going.\n"
	typesHint       = "List every activity type the workflow needs under the trigger's types; without types, GitHub runs it only on opened, synchronize and reopened.\n"
)

var all = []string{"--empty-permissions", "--concurrency", "--pr-types=labeled"}

func TestRunClean(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run(append(all, filepath.Join("testdata", "clean.yml")), &stdout, &stderr)

	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}

func TestRunNoFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--concurrency"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
}

func TestRunFindings(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join("testdata", "missing-all.yml")
	expression := filepath.Join("testdata", "concurrency-expression.yml")
	types := filepath.Join("testdata", "types-mapping.yml")

	code := run(append(all, expression, missing, types), &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := expression + ":1: top-level permissions is not {}\n" +
		expression + `:4: warning: top-level concurrency cancel-in-progress "${{ github.event_name == 'pull_request' }}" is an expression this hook can't check` + "\n" +
		expression + ":1: pull_request has no types, so GitHub's default (opened, synchronize, reopened) does not include labeled\n" +
		missing + ":1: top-level permissions is not {}\n" +
		missing + ":1: no top-level concurrency\n" +
		missing + ":1: pull_request has no types, so GitHub's default (opened, synchronize, reopened) does not include labeled\n" +
		types + ":1: top-level permissions is not {}\n" +
		types + ":1: no top-level concurrency\n" +
		types + ":4: pull_request types do not include labeled\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if want := permissionsHint + concurrencyHint + typesHint; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

func TestRunTypesOnly(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "missing-all.yml")

	code := run([]string{"--pr-types= labeled , ,labeled", "--pr-types=edited,opened", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + ":1: pull_request has no types, so GitHub's default (opened, synchronize, reopened) does not include labeled, edited\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != typesHint {
		t.Errorf("stderr %q, want only %q", stderr.String(), typesHint)
	}
}

func TestRunWarningsOnly(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "concurrency-expression.yml")

	code := run([]string{"--concurrency", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
	want := path + `:4: warning: top-level concurrency cancel-in-progress "${{ github.event_name == 'pull_request' }}" is an expression this hook can't check` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "" {
		t.Errorf("stderr %q, want none", stderr.String())
	}
}

func TestRunUnneededAllow(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "unneeded-allow-push.yml")

	code := run([]string{"--empty-permissions", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if want := path + ":1: " + unneeded + "\n" + path + ":2: " + unneeded + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), allowHint)
	}
}

func TestRunUnneededAllowAndMissing(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "unneeded-and-missing.yml")

	code := run([]string{"--empty-permissions", "--concurrency", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + ":1: no top-level concurrency\n" + path + ":2: " + unneeded + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != permissionsHint+concurrencyHint+allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), permissionsHint+concurrencyHint+allowHint)
	}
}

func TestRunMissingFileStillChecksTheRest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join("testdata", "missing.yml")
	readAll := filepath.Join("testdata", "permissions-read-all.yml")

	code := run([]string{"--empty-permissions", missing, readAll}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if !strings.HasPrefix(stderr.String(), missing+": open ") || !strings.HasSuffix(stderr.String(), "\n"+permissionsHint) {
		t.Errorf("stderr %q, want the open error, then only the permissions hint", stderr.String())
	}
	if want := readAll + ":2: top-level permissions is not {}\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunMissingFileAlone(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--concurrency", filepath.Join("testdata", "missing.yml")}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if !strings.HasSuffix(stderr.String(), "\n"+concurrencyHint) || strings.Contains(stderr.String(), permissionsHint) {
		t.Errorf("stderr %q, want the open error, then only the concurrency hint", stderr.String())
	}
}

func TestRunBadFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string // in stderr
	}{
		{"no check", []string{filepath.Join("testdata", "missing-all.yml")}, "select at least one check"},
		{"no types", []string{"--pr-types="}, "list at least one type"},
		{"blank types", []string{"--pr-types= , "}, "list at least one type"},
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
	perms := policy{emptyPermissions: true}
	conc := policy{concurrency: true}
	every := policy{emptyPermissions: true, concurrency: true, prTypes: []string{"labeled"}}
	types := func(t ...string) policy { return policy{prTypes: t} }
	const noTypes = "has no types, so GitHub's default (opened, synchronize, reopened) does not include"

	tests := []struct {
		file string // in testdata/
		p    policy
		// "line text", with "warn " in front of a warning.
		want []string
	}{
		{"clean.yml", every, nil},
		{"push-only.yml", every, nil},
		{"no-on.yml", every, nil},
		{"empty.yml", every, nil},
		{"comment-only.yml", every, nil},
		{"missing-all.yml", policy{emptyPermissions: true, concurrency: true, prTypes: []string{"labeled", "opened"}}, []string{
			"1 top-level permissions is not {}",
			"1 no top-level concurrency",
			"1 pull_request " + noTypes + " labeled",
		}},
		{"missing-all.yml", types("opened", "synchronize", "reopened"), nil},
		{"permissions-read-all.yml", perms, []string{"2 top-level permissions is not {}"}},
		{"permissions-mapping.yml", perms, []string{"2 top-level permissions is not {}"}},
		{"permissions-null.yml", perms, []string{"2 top-level permissions is not {}"}},
		{"permissions-alias.yml", perms, nil},
		{"concurrency-string.yml", conc, []string{"2 top-level concurrency does not set cancel-in-progress: true"}},
		{"concurrency-false.yml", conc, []string{"2 top-level concurrency does not set cancel-in-progress: true"}},
		{"concurrency-quoted.yml", conc, []string{"2 top-level concurrency does not set cancel-in-progress: true"}},
		{"concurrency-true-case.yml", conc, nil},
		{"concurrency-expression.yml", conc, []string{
			`warn 4 top-level concurrency cancel-in-progress "${{ github.event_name == 'pull_request' }}" is an expression this hook can't check`,
		}},
		// Aliases are followed and reported where they are used.
		{"concurrency-alias.yml", conc, []string{
			`warn 13 top-level concurrency cancel-in-progress "${{ inputs.cancel }}" is an expression this hook can't check`,
		}},
		{"concurrency-cancel-alias.yml", conc, []string{
			`warn 10 top-level concurrency cancel-in-progress "${{ inputs.cancel }}" is an expression this hook can't check`,
		}},
		{"types-mapping.yml", types("labeled", "opened"), []string{
			"4 pull_request types do not include labeled",
			"6 pull_request_target types do not include opened",
		}},
		{"types-default.yml", types("labeled"), []string{
			"3 pull_request " + noTypes + " labeled",
			"4 pull_request_target " + noTypes + " labeled",
		}},
		{"types-default.yml", types("opened", "reopened"), nil},
		{"types-list.yml", types("labeled"), []string{"3 pull_request_target " + noTypes + " labeled"}},
		{"types-alias.yml", types("labeled", "synchronize"), []string{
			"3 pull_request types do not include synchronize",
			"6 pull_request_target types do not include synchronize",
		}},
		{"on-alias.yml", every, []string{
			"1 top-level permissions is not {}",
			"1 no top-level concurrency",
			"3 pull_request " + noTypes + " labeled",
		}},
		{"allow-file.yml", every, nil},
		{"allow-file-scalar.yml", every, nil},
		{"allow-checks.yml", every, nil},
		{"allow-permissions-key.yml", every, []string{"1 pull_request " + noTypes + " labeled"}},
		// A marker that exempts nothing is reported, wherever the hook honours
		// one: every selected check passes here, a check that isn't selected
		// needs no marker, and a workflow pull requests don't trigger isn't
		// checked at all.
		{"unneeded-allow.yml", every, []string{"2 " + unneeded, "4 " + unneeded, "5 " + unneeded}},
		{"unneeded-allow.yml", policy{emptyPermissions: true}, []string{"2 " + unneeded, "4 " + unneeded, "5 " + unneeded}},
		{"unneeded-allow-push.yml", every, []string{"1 " + unneeded, "2 " + unneeded}},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s %+v", tt.file, tt.p), func(t *testing.T) {
			findings, err := checkFile(filepath.Join("testdata", tt.file), tt.p)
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
		{"[push, pull_request]", true},
		{"[push, workflow_dispatch]", false},
		{"{push: {}, pull_request_target: {}}", true},
		{"{push: {}, workflow_call: {}}", false},
		{"[]", false},
	}
	for _, tt := range tests {
		t.Run(tt.on, func(t *testing.T) {
			findings, err := check(strings.NewReader("on: "+tt.on+"\n"), policy{emptyPermissions: true})
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			if got := len(findings) > 0; got != tt.want {
				t.Errorf("checked %t, want %t (findings %v)", got, tt.want, findings)
			}
		})
	}
}

func TestCheckInvalidYAML(t *testing.T) {
	if _, err := check(strings.NewReader("on: [unclosed"), policy{concurrency: true}); err == nil {
		t.Fatal("want an error for invalid YAML")
	}
}
