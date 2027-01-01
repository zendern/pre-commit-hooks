package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const allowHint = "Remove each allow marker that is not needed: the line passes without it, and a marker left in place would hide a later problem there.\n"

const hint = "Pin all the actions of one repository to one version, or put `# consistent-action-refs: allow` on a uses: line that has to differ.\n"

func paths(files ...string) []string {
	all := make([]string, 0, len(files))
	for _, f := range files {
		all = append(all, filepath.Join("testdata", f))
	}
	return all
}

func TestRunConsistent(t *testing.T) {
	tests := [][]string{
		{"ci.yml", "release.yml"},
		// Skipped refs don't count, whatever their versions.
		{"skipped.yml", "skipped-other.yml"},
		// Marked refs don't count either. Each marker here is needed: its
		// version differs from another use of the action.
		{"ci.yml", "allow-marker.yml", "reusable-v1.yml"},
		// A quoted value's comment-like tail and spaces aren't part of the
		// version.
		{"ci.yml", "quoted.yml"},
		{"ci.yml", "empty.yml", "no-steps.yml"},
		nil,
	}
	for _, files := range tests {
		t.Run(strings.Join(files, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			code := run(paths(files...), &stdout, &stderr)

			if code != 0 || stdout.String() != "" || stderr.String() != "" {
				t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestRunUnneededAllow(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := paths("ci.yml", "unneeded-allow.yml")
	unneeded := args[1]

	code := run(args, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	// setup-go@v4 differs from ci.yml's v5, and the expression's warning is
	// dropped, so those markers are needed. The others match every other use,
	// or name nothing with a version.
	marker := `: "# consistent-action-refs: allow" is not needed` + "\n"
	if want := unneeded + ":2" + marker + unneeded + ":7" + marker + unneeded + ":9" + marker + unneeded + ":10" + marker; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), allowHint)
	}
}

func TestRunUnneededAllowAndDrift(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := paths("ci.yml", "unneeded-and-drift.yml")
	ci, drift := args[0], args[1]

	code := run(args, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := ci + ":5: actions/checkout@v4 also used at v3\n" +
		drift + ":5: actions/checkout@v3 also used at v4\n" +
		drift + `:6: "# consistent-action-refs: allow" is not needed` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint+allowHint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint+allowHint)
	}
}

func TestRunDrift(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := paths("drift.yml", "ci.yml", "release.yml", "composite-action.yml")
	drift, ci, release, action := args[0], args[1], args[2], args[3]

	code := run(args, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := drift + ":5: actions/checkout@v5 also used at v4, v6\n" +
		drift + ":6: Actions/Setup-Go@v5 also used at v6\n" +
		drift + ":10: actions/checkout@v6 also used at v4, v5\n" +
		ci + ":5: actions/checkout@v4 also used at v5, v6\n" +
		ci + ":6: actions/setup-go@v5 also used at v6\n" +
		release + ":5: actions/checkout@v4 also used at v5, v6\n" +
		release + ":7: actions/setup-go@v5 also used at v6\n" +
		action + ":5: actions/setup-go@v6 also used at v5\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunReusableWorkflows(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "reusable.yml")

	code := run([]string{path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + ":3: octo-org/shared/.github/workflows/ci.yml@v1 also used at v2 (octo-org/shared)\n" +
		path + ":5: octo-org/shared/.github/workflows/ci.yml@v2 also used at v1 (octo-org/shared)\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

// A repository's actions and reusable workflows are released together under one
// tag, so they are compared with each other. A repository whose name only
// starts the same is another one.
func TestRunSameRepository(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := filepath.Join("testdata", "same-repo.yml")

	code := run([]string{path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + ":5: octo-org/shared/setup@v1 also used at v2 (octo-org/shared)\n" +
		path + ":6: Octo-Org/Shared/checks@v2 also used at v1 (Octo-Org/Shared)\n" +
		path + ":9: octo-org/shared/.github/workflows/ci.yml@v1 also used at v2 (octo-org/shared)\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

// Git refs are case-sensitive, so V4 and v4 are different versions.
func TestRunVersionCase(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := paths("version-case.yml", "release.yml")

	code := run(args, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := args[0] + ":5: ACTIONS/CHECKOUT@V4 also used at v4\n" +
		args[1] + ":5: actions/checkout@v4 also used at V4\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunExpressionWarns(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := paths("expression.yml", "ci.yml")

	code := run(args, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
	want := args[0] + `:5: warning: uses "actions/checkout@${{ inputs.ref }}", an expression this hook can't check` + "\n" +
		args[0] + `:8: warning: uses "${{ inputs.workflow }}", an expression this hook can't check` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "" {
		t.Errorf("stderr %q, want none", stderr.String())
	}
}

func TestRunExpressionAndDrift(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := paths("expression.yml", "reusable.yml")

	code := run(args, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := args[0] + `:5: warning: uses "actions/checkout@${{ inputs.ref }}", an expression this hook can't check` + "\n" +
		args[0] + `:8: warning: uses "${{ inputs.workflow }}", an expression this hook can't check` + "\n" +
		args[1] + ":3: octo-org/shared/.github/workflows/ci.yml@v1 also used at v2 (octo-org/shared)\n" +
		args[1] + ":5: octo-org/shared/.github/workflows/ci.yml@v2 also used at v1 (octo-org/shared)\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

// A file that can't be read or parsed fails the hook, and the rest are still
// compared.
func TestRunUnreadableFileStillChecksTheRest(t *testing.T) {
	for _, bad := range []string{"missing.yml", "invalid-yaml.txt"} {
		t.Run(bad, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := paths(bad, "ci.yml", "drift.yml")

			code := run(args, &stdout, &stderr)

			if code != 1 {
				t.Fatalf("code %d, want 1", code)
			}
			if !strings.HasPrefix(stderr.String(), args[0]+": ") || !strings.HasSuffix(stderr.String(), hint) {
				t.Errorf("stderr %q, want the file's error, then the hint", stderr.String())
			}
			if want := args[1] + ":5: actions/checkout@v4 also used at v5, v6\n"; !strings.HasPrefix(stdout.String(), want) {
				t.Errorf("stdout %q, want it to start with %q", stdout.String(), want)
			}
		})
	}
}

func TestRunUnreadableFileAlone(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run(paths("missing.yml"), &stdout, &stderr); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Errorf("stdout %q, want none", stdout.String())
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		file string   // in testdata/
		want []string // "action version line", or "warn value line"
	}{
		{"ci.yml", []string{"actions/checkout v4 5", "actions/setup-go v5 6"}},
		{"drift.yml", []string{"actions/checkout v5 5", "Actions/Setup-Go v5 6", "actions/checkout v6 10"}},
		{"composite-action.yml", []string{"actions/setup-go v6 5"}},
		{"reusable.yml", []string{
			"octo-org/shared/.github/workflows/ci.yml v1 3",
			"octo-org/shared/.github/workflows/ci.yml v2 5",
		}},
		{"skipped.yml", nil},
		{"expression.yml", []string{
			"warn actions/checkout@${{ inputs.ref }} 5",
			"warn ${{ inputs.workflow }} 8",
		}},
		// Marked refs are returned for run to judge whether each marker is
		// needed.
		{"allow-marker.yml", []string{
			"marked actions/checkout v5 5",
			"marked actions/setup-go v4 6",
			"marked octo-org/shared/.github/workflows/ci.yml v2 8",
		}},
		{"quoted.yml", []string{
			"actions/checkout v4 5",
			"actions/setup-go v5 6",
			"actions/cache  7",
			" v1 8",
		}},
		// Aliases are followed and reported where they are used: the
		// outermost alias's line, which for a job reused whole is its key's.
		{"alias.yml", []string{
			"actions/setup-go v5 8",
			"actions/checkout v4 9",
			"actions/setup-go v5 10",
			"actions/checkout v4 10",
			"actions/setup-go v5 13",
			"actions/checkout v4 13",
			"actions/setup-go v5 17",
		}},
		// A marker on an alias leaves out that use; one on the anchor, every
		// use.
		{"alias-allow.yml", []string{
			"actions/setup-go v4 9",
			"marked actions/setup-go v4 10",
			"marked actions/setup-go v4 13",
			"marked actions/setup-go v4 17",
			"marked actions/checkout v3 18",
			"marked actions/checkout v2 19",
			"actions/checkout v3 20",
		}},
		{"alias-runs.yml", []string{"actions/setup-go v4 5"}},
		{"empty.yml", nil},
		{"no-steps.yml", nil},
	}

	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			refs, _, err := checkFile(filepath.Join("testdata", tt.file))
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			var got []string
			for _, r := range refs {
				g := fmt.Sprint(r.action, " ", r.version, " ", r.line)
				if r.marked {
					g = "marked " + g
				}
				if r.warn {
					g = fmt.Sprint("warn ", r.value, " ", r.line)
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
	if _, _, err := check(strings.NewReader("jobs: [unclosed")); err == nil {
		t.Fatal("want an error for invalid YAML")
	}
}

func TestRepoFiles(t *testing.T) {
	fsys := fstest.MapFS{
		".github/workflows/ci.yml":              {},
		".github/workflows/release.yaml":        {},
		".github/workflows/notes.md":            {},
		".github/workflows/nested/skip.yml":     {},
		".github/actions/setup/action.yml":      {},
		".github/actions/deep/tree/action.yaml": {},
		".github/actions/setup/other.yml":       {},
		".github/actions/setup/action.json":     {},
		".github/dependabot.yml":                {},
		"action.yml":                            {},
		".github/workflows/actions.lock":        {},
		".github/actions/setup/README.md":       {},
		".github/actions/setup/action.yml.orig": {},
		".github/workflows.yml":                 {},
		".github/actionsx/setup/action.yml":     {},
	}

	got, err := repoFiles(fsys)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		".github/actions/deep/tree/action.yaml",
		".github/actions/setup/action.yml",
		".github/workflows/ci.yml",
		".github/workflows/release.yaml",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("repoFiles = %q, want %q", got, want)
	}
}

func TestRepoFilesNoGitHubDir(t *testing.T) {
	got, err := repoFiles(fstest.MapFS{"main.go": {}})
	if err != nil || len(got) != 0 {
		t.Fatalf("repoFiles = %q, %v; want none and no error", got, err)
	}
}

// deniedFS fails to open anything, as a directory without read permission
// does.
type deniedFS struct{}

func (deniedFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

func TestRepoFilesError(t *testing.T) {
	_, err := repoFiles(deniedFS{})
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("repoFiles error %v, want %v", err, fs.ErrPermission)
	}
}

// TestRunRepo runs the hook in a directory with a repository's .github
// layout, plus an action.yml at the root given as an argument.
func TestRunRepo(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".github/workflows/ci.yml", "jobs:\n  a:\n    steps:\n      - uses: actions/checkout@v4\n")
	write(".github/actions/setup/action.yml", "runs:\n  using: composite\n  steps:\n    - uses: actions/checkout@v5\n")
	write("action.yml", "runs:\n  using: composite\n  steps:\n    - uses: actions/checkout@v6\n")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer

	// A file in .github given as an argument too is read once.
	code := run([]string{".github/workflows/ci.yml", "action.yml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1; stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	want := ".github/actions/setup/action.yml:4: actions/checkout@v5 also used at v4, v6\n" +
		".github/workflows/ci.yml:4: actions/checkout@v4 also used at v5, v6\n" +
		"action.yml:4: actions/checkout@v6 also used at v4, v5\n"
	if stdout.String() != want {
		t.Fatalf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunUnreadableRepo(t *testing.T) {
	saved := repo
	repo = deniedFS{}
	t.Cleanup(func() { repo = saved })
	var stdout, stderr bytes.Buffer

	code := run(nil, &stdout, &stderr)

	if code != 1 || stderr.String() == "" {
		t.Fatalf("code %d, stderr %q; want 1 and an error", code, stderr.String())
	}
}

// A use at the one version its action has doesn't stop the drift after it
// from being reported.
func TestRunDriftAfterConsistent(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "ci.yml")
	content := "jobs:\n  a:\n    steps:\n      - uses: actions/setup-go@v6\n      - uses: actions/checkout@v4\n      - uses: actions/checkout@v5\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer

	code := run([]string{file}, &stdout, &stderr)

	want := file + ":5: actions/checkout@v4 also used at v5\n" +
		file + ":6: actions/checkout@v5 also used at v4\n"
	if code != 1 || stdout.String() != want {
		t.Fatalf("code %d, stdout %q; want 1 and %q", code, stdout.String(), want)
	}
}
