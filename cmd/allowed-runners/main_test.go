package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	allowFlag = "--allow=ubuntu-24.04,ubuntu-24.04-arm,self-hosted,big"
	allowHint = "Remove each allow marker that is not needed: the line passes without it, and a marker left in place would hide a later problem there.\n"
	hint      = "Allowed runners: ubuntu-24.04, ubuntu-24.04-arm, self-hosted, big. Use one of them, add the label to --allow, or put `# allowed-runners: allow` on the runs-on line of a job that has to run elsewhere.\n"
)

// testPolicy is what allowFlag parses to.
func testPolicy() policy {
	p := policy{set: map[string]bool{}}
	p.add("ubuntu-24.04,ubuntu-24.04-arm,self-hosted,big")
	return p
}

func TestRunAllowed(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{allowFlag, filepath.Join("testdata", "allowed.yml")}, &stdout, &stderr)

	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}

func TestRunNoFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{allowFlag}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
}

func TestRunNotAllowed(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "several-jobs.yml")

	code := run([]string{allowFlag, path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:3: job "a" runs on "ubuntu-22.04", not an allowed label` + "\n" +
		path + `:7: job "c" runs on "macos-15", not an allowed label` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunGroupNotAllowed(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "group-only.yml")

	code := run([]string{allowFlag, path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:4: job "a" runs on group "other", not an allowed group` + "\n" +
		path + `:7: job "b" runs on group "other", not an allowed group` + "\n" +
		path + `:8: job "b" runs on "ubuntu-22.04", not an allowed label` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunUnneededAllow(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "unneeded-and-not-allowed.yml")

	code := run([]string{allowFlag, path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:3: job "a" runs on "ubuntu-22.04", not an allowed label` + "\n" +
		path + `:5: "# allowed-runners: allow" is not needed` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint+allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint+allowHint)
	}
}

func TestRunOnlyUnneededAllow(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "unneeded-allow.yml")

	code := run([]string{allowFlag, path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	marker := `: "# allowed-runners: allow" is not needed` + "\n"
	if want := path + ":3" + marker + path + ":8" + marker + path + ":11" + marker; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), allowHint)
	}
}

func TestRunExpressionWarns(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "expression.yml")

	code := run([]string{allowFlag, path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
	want := path + `:3: warning: job "a" runs on "${{ matrix.os }}", an expression this hook can't check` + "\n" +
		path + `:5: warning: job "b" runs on "${{ inputs.label }}", an expression this hook can't check` + "\n" +
		path + `:8: warning: job "c" runs on group "${{ vars.GROUP }}", an expression this hook can't check` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "" {
		t.Errorf("stderr %q, want none", stderr.String())
	}
}

func TestRunExpressionAndNotAllowed(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "expression-and-disallowed.yml")

	code := run([]string{allowFlag, path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:3: warning: job "a" runs on "${{ matrix.os }}", an expression this hook can't check` + "\n" +
		path + `:5: job "b" runs on "ubuntu-22.04", not an allowed label` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunMissingFileStillChecksTheRest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join("testdata", "missing.yml")
	other := filepath.Join("testdata", "scalar.yml")

	code := run([]string{allowFlag, missing, other}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if !strings.HasPrefix(stderr.String(), missing+": open ") || !strings.HasSuffix(stderr.String(), hint) {
		t.Errorf("stderr %q, want the open error, then the hint", stderr.String())
	}
	if want := other + `:3: job "a" runs on "ubuntu-latest", not an allowed label` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunMissingFileAlone(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{allowFlag, filepath.Join("testdata", "missing.yml")}, &stdout, &stderr); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
}

// The list may be split across flags and padded; blank and repeated names
// (in any case) are dropped, and the hint names each once, as first given.
func TestRunAllowList(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "several-jobs.yml")

	code := run([]string{"--allow= , ubuntu-24.04, ,UBUNTU-24.04", "--allow", "macos-15,,", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if want := path + `:3: job "a" runs on "ubuntu-22.04", not an allowed label` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	want := "Allowed runners: ubuntu-24.04, macos-15. Use one of them, add the label to --allow, or put `# allowed-runners: allow` on the runs-on line of a job that has to run elsewhere.\n"
	if stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

func TestRunBadFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string // in stderr
	}{
		{"missing allow", []string{filepath.Join("testdata", "scalar.yml")}, "--allow is required"},
		{"empty allow", []string{"--allow="}, "--allow is required"},
		{"blank allow", []string{"--allow= , ,"}, "--allow is required"},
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
		file string   // in testdata/
		want []string // "job label line", "group" before a group name
	}{
		{"allowed.yml", nil},
		{"scalar.yml", []string{"a ubuntu-latest 3"}},
		{"quoted-with-comment.yml", []string{"a macos-15 3"}},
		{"flow-list.yml", []string{"a windows-2025 3"}},
		{"block-list.yml", []string{"a ubuntu-22.04 5"}},
		{"group-labels.yml", []string{"a ubuntu-22.04 5"}},
		{"group-only.yml", []string{"group a other 4", "group b other 7", "b ubuntu-22.04 8"}},
		{"several-jobs.yml", []string{"a ubuntu-22.04 3", "c macos-15 7"}},
		// GitHub's labels are case-insensitive.
		{"label-case.yml", []string{"b Macos-15 5"}},
		{"expression.yml", []string{
			"warn a ${{ matrix.os }} 3",
			"warn b ${{ inputs.label }} 5",
			"warn group c ${{ vars.GROUP }} 8",
		}},
		{"expression-allow.yml", nil},
		{"expression-and-disallowed.yml", []string{"warn a ${{ matrix.os }} 3", "b ubuntu-22.04 5"}},
		{"allow-marker.yml", []string{"e ubuntu-22.04 17"}},
		{"reusable-workflow-call.yml", nil},
		{"empty.yml", nil},
		{"no-jobs.yml", nil},
		// Aliases are followed and reported where they are used: the alias's
		// line, or the job's key for a job reused whole.
		{"alias-scalar.yml", []string{"a ubuntu-22.04 5"}},
		{"alias-reused-job.yml", []string{"test ubuntu-22.04 3", "alt-test ubuntu-22.04 4"}},
		{"alias-list-item.yml", []string{"a macos-15 7", "b macos-15 9"}},
		{"alias-labels.yml", []string{
			"group a other 4",
			"a ubuntu-22.04 5",
			"b ubuntu-22.04 9",
			"group c other 11",
			"c ubuntu-22.04 11",
		}},
		{"alias-group.yml", []string{"group a other 6"}},
		// A marker on the alias exempts that use; one on the anchor, every use.
		{"alias-allow.yml", []string{"c ubuntu-22.04 10", "g macos-15 15"}},
		// A marker that exempts nothing is reported, wherever the hook looks
		// for one. One that silences an expression's warning is used.
		{"unneeded-allow.yml", []string{"unused 3", "unused 8", "unused 11"}},
	}

	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			findings, err := checkFile(filepath.Join("testdata", tt.file), testPolicy())
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			var got []string
			for _, f := range findings {
				g := fmt.Sprint(f.job, " ", f.label, " ", f.line)
				if f.group {
					g = "group " + g
				}
				if f.warn {
					g = "warn " + g
				}
				if f.unused {
					g = fmt.Sprint("unused ", f.line)
				}
				got = append(got, g)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckInvalidYAML(t *testing.T) {
	if _, err := check(strings.NewReader("jobs: [unclosed"), testPolicy()); err == nil {
		t.Fatal("want an error for invalid YAML")
	}
}
