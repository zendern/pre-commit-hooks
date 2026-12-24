package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zendern/pre-commit-hooks/internal/allow"
)

const hint = "Freeze each rev with `prek autoupdate --freeze` or `pre-commit autoupdate --freeze` (both also update it), or put `# require-frozen-hooks: allow` on a rev line that has to stay as it is.\n"

func testdata(name string) string { return filepath.Join("testdata", name) }

func TestRun(t *testing.T) {
	tests := []struct {
		file   string
		code   int
		stdout []string // each without the leading path
		stderr string
	}{
		{file: "frozen.yaml"},
		{file: "allowed.yaml"},
		{file: "empty.yaml"},
		{file: "repos-not-a-list.yaml"},
		{
			file: "unfrozen.yaml",
			code: 1,
			stdout: []string{
				`:3: https://github.com/example/tag rev "v1.2.3" is not a full commit SHA`,
				`:7: https://github.com/example/tag-says-frozen rev "v1.2.3" is not a full commit SHA`,
				`:11: https://github.com/example/short rev "83d9cd6" is not a full commit SHA`,
				`:15: https://github.com/example/no-comment rev has no "# frozen: <tag>" comment`,
				`:19: https://github.com/example/other-comment rev has no "# frozen: <tag>" comment`,
				`:23: https://github.com/example/no-tag rev has no "# frozen: <tag>" comment`,
				`:27: https://github.com/example/too-long rev "83d9cd684c87d95d656c1458ef04895a7f1cbd8e0" is not a full commit SHA`,
				`:30: https://github.com/example/no-rev has no rev`,
			},
			stderr: hint,
		},
		{
			file:   "marker-not-needed.yaml",
			code:   1,
			stdout: []string{`:3: "# require-frozen-hooks: allow" is not needed`},
			stderr: allow.Hint + "\n",
		},
		{
			// The second repo reuses a frozen rev, comment included.
			file:   "aliases.yaml",
			code:   1,
			stdout: []string{`:10: https://github.com/example/bare rev has no "# frozen: <tag>" comment`},
			stderr: hint,
		},
		{
			file:   "odd-shapes.yaml",
			code:   1,
			stdout: []string{`:6: https://github.com/example/rev-is-a-list rev "" is not a full commit SHA`},
			stderr: hint,
		},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			path := testdata(tt.file)

			code := run([]string{path}, &stdout, &stderr)

			want := ""
			for _, line := range tt.stdout {
				want += path + line + "\n"
			}
			if code != tt.code {
				t.Errorf("code %d, want %d", code, tt.code)
			}
			if stdout.String() != want {
				t.Errorf("stdout:\n%swant:\n%s", stdout.String(), want)
			}
			if stderr.String() != tt.stderr {
				t.Errorf("stderr %q, want %q", stderr.String(), tt.stderr)
			}
		})
	}
}

// A file that can't be read or parsed fails the run without hiding the others.
func TestRunSeveralFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing, invalid, tag := testdata("missing.yaml"), testdata("invalid-yaml.txt"), testdata("odd-shapes.yaml")

	code := run([]string{missing, invalid, tag}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("code %d, want 1", code)
	}
	if !strings.HasPrefix(stdout.String(), tag+":6: ") {
		t.Errorf("stdout %q, want a finding in %s", stdout.String(), tag)
	}
	for _, want := range []string{missing + ": ", invalid + ": ", hint} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr %q does not contain %q", stderr.String(), want)
		}
	}
}

func TestRunUnreadableOnly(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{testdata("missing.yaml")}, &stdout, &stderr); code != 1 {
		t.Errorf("code %d, want 1", code)
	}
}

func TestRunNoFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run(nil, &stdout, &stderr); code != 0 || stdout.Len() > 0 || stderr.Len() > 0 {
		t.Errorf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}
