package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

const hint = "Add the missing hooks to the config, or drop a requirement with --skip=<hook id>.\n"

func testdata(name string) string { return filepath.Join("testdata", name) }

func TestRunClean(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--preset=base,go", testdata("complete.yaml")}, &stdout, &stderr)

	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}

func TestRunNoFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--preset=base"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
}

func TestRunMissing(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := testdata("partial.yaml")

	code := run([]string{"--preset=base,github-actions", "--ids=check-yaml,actionlint", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `: missing one of "gitleaks", "gitleaks-docker", "gitleaks-system", "trufflehog", "detect-secrets" (preset base)` + "\n" +
		path + `: missing hook "detect-private-key" (preset base)` + "\n" +
		path + `: missing hook "check-yaml" (preset base)` + "\n" +
		path + `: missing hook "zizmor" (preset github-actions)` + "\n" +
		path + `: missing hook "no-latest-runners" (preset github-actions)` + "\n" +
		path + `: missing hook "require-timeouts" (preset github-actions)` + "\n" +
		path + `: missing hook "gh-actions-lock-verify-local" (preset github-actions)` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if stderr.String() != hint {
		t.Errorf("stderr %q, want %q", stderr.String(), hint)
	}
}

func TestRunSkip(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := testdata("partial.yaml")

	code := run([]string{
		"--preset=base,github-actions", "--skip=trufflehog, zizmor", "--skip=require-timeouts",
		"--ids=check-yaml", "--skip=check-yaml", path,
	}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `: missing hook "detect-private-key" (preset base)` + "\n" +
		path + `: missing hook "no-latest-runners" (preset github-actions)` + "\n" +
		path + `: missing hook "gh-actions-lock-verify-local" (preset github-actions)` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunListsAndRepeats(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := testdata("empty.yaml")

	// Spaces and empty items are ignored, a flag can be repeated, and a
	// requirement asked for twice is reported once, where it first appears.
	code := run([]string{
		"--preset= signed-commits ,,conventional-commits", "--preset=signed-commits",
		"--ids=, commitlint,commitizen,verify-commits", "--ids=b,a", "--ids=a", path,
	}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `: missing hook "verify-commits" (preset signed-commits)` + "\n" +
		path + `: missing one of "conventional-pre-commit", "commitizen", "commitlint" (preset conventional-commits)` + "\n" +
		path + `: missing hook "commitlint" (--ids)` + "\n" +
		path + `: missing hook "commitizen" (--ids)` + "\n" +
		path + `: missing hook "b" (--ids)` + "\n" +
		path + `: missing hook "a" (--ids)` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunOnlyIDs(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--ids=actionlint", testdata("partial.yaml")}, &stdout, &stderr)

	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}

func TestRunEverythingSkipped(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--preset=signed-commits", "--skip=verify-commits", testdata("empty.yaml")}, &stdout, &stderr)

	if code != 0 || stdout.String() != "" {
		t.Fatalf("code %d, stdout %q; want 0 and no output", code, stdout.String())
	}
}

func TestRunSeveralFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := testdata("missing.yaml")
	invalid := testdata("invalid-yaml.txt")
	complete := testdata("complete.yaml")
	empty := testdata("empty.yaml")

	code := run([]string{"--ids=gitleaks", missing, invalid, complete, empty}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if want := empty + `: missing hook "gitleaks" (--ids)` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	lines := strings.Split(stderr.String(), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], missing+": open ") ||
		!strings.HasPrefix(lines[1], invalid+": yaml: ") || lines[2]+"\n" != hint {
		t.Errorf("stderr %q, want the open error, the parse error, then the hint", stderr.String())
	}
}

func TestRunUnreadableFileAlone(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--ids=gitleaks", testdata("missing.yaml")}, &stdout, &stderr); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Errorf("stdout %q, want none", stdout.String())
	}
}

func TestRunNeedsARequirement(t *testing.T) {
	for _, args := range [][]string{nil, {"--skip=gitleaks"}, {"--preset=", "--ids=,"}} {
		var stdout, stderr bytes.Buffer

		code := run(append(args, testdata("empty.yaml")), &stdout, &stderr)

		if code != 2 {
			t.Fatalf("%q: code %d, want 2", args, code)
		}
		if want := "pass --preset or --ids to say which hooks are required\n"; stderr.String() != want || stdout.String() != "" {
			t.Errorf("%q: stdout %q, stderr %q, want only %q", args, stdout.String(), stderr.String(), want)
		}
	}
}

func TestRunUnknownPreset(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--preset=base,rust", testdata("empty.yaml")}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("code %d, want 2", code)
	}
	want := `unknown preset "rust"; known presets: base, cloudformation, containers, conventional-commits, github-actions, go, opentofu, python, shell, signed-commits, terraform` + "\n"
	if stderr.String() != want || stdout.String() != "" {
		t.Errorf("stdout %q, stderr %q, want only %q", stdout.String(), stderr.String(), want)
	}
}

func TestRunUnknownFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--bogus"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("code %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "flag provided but not defined: -bogus") {
		t.Errorf("stderr %q, want the flag error", stderr.String())
	}
}

func TestRunBrokenPresets(t *testing.T) {
	saved := presetsYAML
	t.Cleanup(func() { presetsYAML = saved })
	presetsYAML = []byte("base: gitleaks\n")
	var stdout, stderr bytes.Buffer

	code := run([]string{"--preset=base", testdata("empty.yaml")}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if want := "presets.yaml: preset \"base\": want a list\n"; stderr.String() != want || stdout.String() != "" {
		t.Errorf("stdout %q, stderr %q, want only %q", stdout.String(), stderr.String(), want)
	}
}

// TestPresets checks the embedded presets.yaml: every preset has requirements,
// none is an empty list or repeats an id, no preset is defined twice, and no
// requirement's ids are a subset of another's in the same preset, which would
// make one of them redundant.
func TestPresets(t *testing.T) {
	presets, err := parsePresets(presetsYAML)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(presets) == 0 {
		t.Fatal("no presets")
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(presetsYAML, &doc); err != nil {
		t.Fatalf("parse: %v", err)
	}
	names := map[string]bool{}
	for name := range yamlnode.Pairs(yamlnode.Root(&doc)) {
		if names[name.Value] {
			t.Errorf("preset %q is defined twice", name.Value)
		}
		names[name.Value] = true
	}

	for _, name := range slices.Sorted(maps.Keys(presets)) {
		reqs := presets[name]
		if len(reqs) == 0 {
			t.Errorf("preset %q has no requirements", name)
		}
		for i, alts := range reqs {
			if len(alts) == 0 {
				t.Errorf("preset %q requirement %d is an empty list", name, i+1)
			}
			if slices.Contains(alts, "") {
				t.Errorf("preset %q requirement %d has an empty id", name, i+1)
			}
			if len(slices.Compact(slices.Sorted(slices.Values(alts)))) != len(alts) {
				t.Errorf("preset %q requirement %d repeats an id: %q", name, i+1, alts)
			}
			for j, other := range reqs {
				if i != j && len(alts) > 0 && !slices.ContainsFunc(alts, func(id string) bool { return !slices.Contains(other, id) }) {
					t.Errorf("preset %q requirement %d %q is within requirement %d %q", name, i+1, alts, j+1, other)
				}
			}
		}
	}
}

func TestParsePresets(t *testing.T) {
	tests := []struct {
		yaml string
		want string // the presets as name=a|b,c;..., or "error: ..."
	}{
		{"a: [x, [y, z]]\nb: [w]\n", "a=x,y|z;b=w"},
		{"a: []\n", ""},
		{"", "error: want a mapping of preset names to lists"},
		{"- a\n", "error: want a mapping of preset names to lists"},
		{"a: x\n", `error: preset "a": want a list`},
		{"a:\n  - {x: y}\n", `error: preset "a": line 2: want a hook id or a list of hook ids`},
		{"a:\n  - [x, [y]]\n", `error: preset "a": line 2: want a hook id`},
		{"a: [unclosed\n", "error: yaml: line 1: did not find expected ',' or ']'"},
	}
	for _, tt := range tests {
		t.Run(tt.yaml, func(t *testing.T) {
			presets, err := parsePresets([]byte(tt.yaml))
			got := "error: "
			if err != nil {
				got += err.Error()
			} else {
				var parts []string
				for _, name := range slices.Sorted(maps.Keys(presets)) {
					var reqs []string
					for _, alts := range presets[name] {
						reqs = append(reqs, strings.Join(alts, "|"))
					}
					parts = append(parts, name+"="+strings.Join(reqs, ","))
				}
				got = strings.Join(parts, ";")
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHookIDs(t *testing.T) {
	tests := []struct {
		file string // in testdata/
		want []string
	}{
		{"complete.yaml", []string{
			"check-added-large-files", "check-case-conflict", "check-executables-have-shebangs", "check-hooks-apply",
			"check-illegal-windows-names", "check-json", "check-merge-conflict",
			"check-shebang-scripts-are-executable", "check-symlinks", "check-toml", "check-vcs-permalinks",
			"check-xml", "check-yaml", "destroyed-symlinks", "detect-aws-credentials", "detect-private-key",
			"end-of-file-fixer", "fix-byte-order-marker", "forbid-new-submodules", "gitleaks", "go-mod-tidy-repo",
			"go-staticcheck-mod", "go-vet", "golangci-lint-fmt", "govulncheck", "mixed-line-ending",
			"no-commit-to-branch", "trailing-whitespace",
		}},
		{"partial.yaml", []string{
			"actionlint", "check-added-large-files", "check-case-conflict", "check-executables-have-shebangs",
			"check-illegal-windows-names", "check-json", "check-merge-conflict",
			"check-shebang-scripts-are-executable", "check-symlinks", "check-toml", "check-vcs-permalinks",
			"check-xml", "destroyed-symlinks", "detect-aws-credentials", "end-of-file-fixer", "fix-byte-order-marker",
			"forbid-new-submodules", "mixed-line-ending", "no-commit-to-branch", "trailing-whitespace",
		}},
		{"aliases.yaml", []string{"check-merge-conflict", "detect-private-key", "end-of-file-fixer", "gitleaks", "trailing-whitespace"}},
		{"odd-shapes.yaml", nil},
		{"repos-not-a-list.yaml", nil},
		{"top-level-list.yaml", nil},
		{"empty.yaml", nil},
		{"comment-only.yaml", nil},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			data, err := os.ReadFile(testdata(tt.file))
			if err != nil {
				t.Fatal(err)
			}
			ids, err := hookIDs(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("hookIDs: %v", err)
			}
			if got := slices.Sorted(maps.Keys(ids)); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDescribe(t *testing.T) {
	tests := []struct {
		r    requirement
		want string
	}{
		{requirement{ids: []string{"a"}, preset: "p"}, `f: missing hook "a" (preset p)`},
		{requirement{ids: []string{"a", "b"}, preset: "p"}, `f: missing one of "a", "b" (preset p)`},
		{requirement{ids: []string{"a"}}, `f: missing hook "a" (--ids)`},
	}
	for _, tt := range tests {
		if got := describe("f", tt.r); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}
