package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	hint      = "Pin runner labels to a version (e.g. ubuntu-24.04) instead of *-latest.\n"
	allowHint = "Remove each allow marker that is not needed: the line passes without it, and a marker left in place would hide a later problem there.\n"
)

func TestRunPinned(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{filepath.Join("testdata", "pinned.yml")}, &stdout, &stderr)

	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}

func TestRunNoFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run(nil, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
}

func TestRunFloating(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "several-jobs.yml")

	code := run([]string{path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:3: job "a" runs on "ubuntu-latest"` + "\n" +
		path + `:7: job "c" runs on "macos-latest"` + "\n"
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

	code := run([]string{path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	marker := `: "# no-latest-runners: allow" is not needed` + "\n"
	want := path + ":3" + marker + path + ":8" + marker + path + ":11" + marker + path + ":12" + marker
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), allowHint)
	}
}

func TestRunUnneededAllowAndFloating(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "unneeded-and-floating.yml")

	code := run([]string{path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:3: job "a" runs on "ubuntu-latest"` + "\n" +
		path + `:5: "# no-latest-runners: allow" is not needed` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint+allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint+allowHint)
	}
}

func TestRunExpressionWarns(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "expression.yml")

	code := run([]string{path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
	if want := path + `:3: warning: job "a" runs on "${{ matrix.os }}", an expression this hook can't check` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "" {
		t.Errorf("stderr %q, want none", stderr.String())
	}
}

func TestRunExpressionAndFloating(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "expression-and-floating.yml")

	code := run([]string{path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `:3: warning: job "a" runs on "${{ matrix.os }}", an expression this hook can't check` + "\n" +
		path + `:5: job "b" runs on "ubuntu-latest"` + "\n"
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
	floating := filepath.Join("testdata", "scalar.yml")

	code := run([]string{missing, floating}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if !strings.HasPrefix(stderr.String(), missing+": open ") || !strings.HasSuffix(stderr.String(), hint) {
		t.Errorf("stderr %q, want the open error, then the hint", stderr.String())
	}
	if want := floating + `:3: job "a" runs on "ubuntu-latest"` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunMissingFileAlone(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{filepath.Join("testdata", "missing.yml")}, &stdout, &stderr); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		file string   // in testdata/
		want []string // "job label line"
	}{
		{"scalar.yml", []string{"a ubuntu-latest 3"}},
		{"quoted-with-comment.yml", []string{"a macos-latest 3"}},
		{"flow-list.yml", []string{"a windows-latest 3"}},
		{"block-list.yml", []string{"a ubuntu-latest 5"}},
		{"group-labels.yml", []string{"a ubuntu-latest 5"}},
		// A group name is not a label, whatever it is called.
		{"group-named-latest.yml", nil},
		{"several-jobs.yml", []string{"a ubuntu-latest 3", "c macos-latest 7"}},
		// GitHub's labels are case-insensitive.
		{"label-case.yml", []string{"a Ubuntu-Latest 3", "b macos-LATEST 5"}},
		{"pinned.yml", nil},
		{"latest-outside-runs-on.yml", nil},
		{"expression.yml", []string{"warn a ${{ matrix.os }} 3"}},
		{"expression-allow.yml", nil},
		{"expression-and-floating.yml", []string{"warn a ${{ matrix.os }} 3", "b ubuntu-latest 5"}},
		{"allow-marker.yml", nil},
		{"reusable-workflow-call.yml", nil},
		{"empty.yml", nil},
		// Aliases are followed and reported where they are used: the alias's
		// line, or the job's key for a job reused whole.
		{"alias-scalar.yml", []string{"a ubuntu-latest 5"}},
		{"alias-reused-job.yml", []string{"test ubuntu-latest 3", "alt-test ubuntu-latest 4"}},
		{"alias-list-item.yml", []string{"a macos-latest 7", "b macos-latest 9"}},
		{"alias-labels.yml", []string{"a ubuntu-latest 5", "b ubuntu-latest 9", "c ubuntu-latest 11"}},
		// A marker on the alias exempts that use; one on the anchor, every use.
		{"alias-allow.yml", []string{"c ubuntu-latest 10", "g macos-latest 15"}},
		// A marker that exempts nothing is reported, wherever the hook looks
		// for one: it would hide a floating label added there later. One
		// that silences an expression's warning is used.
		{"unneeded-allow.yml", []string{"unused 3", "unused 8", "unused 11", "unused 12"}},
	}

	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			findings, err := checkFile(filepath.Join("testdata", tt.file))
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			var got []string
			for _, f := range findings {
				g := fmt.Sprint(f.job, " ", f.label, " ", f.line)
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
	if _, err := check(strings.NewReader("jobs: [unclosed")); err == nil {
		t.Fatal("want an error for invalid YAML")
	}
}
