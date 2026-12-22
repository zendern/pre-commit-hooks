package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	lockedHint = "set locked = true under [settings] and create the lockfile with `mise lock`"
	taskHint   = "define each missing task"
	forbidHint = "remove each forbidden file"
)

// layout copies a testdata config into a new directory as name, creates files
// beside it (a mode with fs.ModeDir makes a directory, fs.ModeSymlink a broken
// link), and returns the config's path.
func layout(t *testing.T, fixture, name string, files map[string]fs.FileMode) string {
	t.Helper()
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for file, mode := range files {
		full := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if mode&fs.ModeDir != 0 {
			err = os.Mkdir(full, 0o755)
		} else if mode&fs.ModeSymlink != 0 {
			err = os.Symlink(filepath.Join(dir, "nowhere"), full)
		} else {
			err = os.WriteFile(full, []byte("#!/bin/sh\n"), mode)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestRunClean(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := layout(t, "locked.toml", "mise.toml", map[string]fs.FileMode{"mise.lock": 0o644})

	code := run([]string{"--locked", "--tasks=build,lint:go", "--forbid=Makefile", path}, &stdout, &stderr)

	if code != 0 || stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("code %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
}

func TestRunNoFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if code := run([]string{"--locked"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d, want 0", code)
	}
}

func TestRunLocked(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := layout(t, "not-locked.toml", "mise.toml", nil)

	code := run([]string{"--locked", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + ": [settings] locked is not true\n" +
		path + ": lockfile mise.lock is missing\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if want := "To fix: " + lockedHint + ".\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

func TestRunTasks(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := layout(t, "inline-tasks.toml", "mise.toml", nil)

	code := run([]string{"--tasks=test, fmt,,ci:all", "--tasks=build", "--tasks=lint", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := path + `: task "build" is not defined` + "\n" +
		path + `: task "lint" is not defined` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if want := "To fix: " + taskHint + ".\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

func TestRunForbid(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := layout(t, "empty.toml", "mise.toml", map[string]fs.FileMode{"Makefile": 0o644})

	code := run([]string{"--forbid=Taskfile.yml,Makefile", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if want := path + `: forbidden file "Makefile" exists` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if want := "To fix: " + forbidHint + ".\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

func TestRunEveryCheckFails(t *testing.T) {
	var stdout, stderr bytes.Buffer
	path := layout(t, "empty.toml", ".mise.toml", map[string]fs.FileMode{"mise.lock": 0o644, "Taskfile.yml": 0o644})

	code := run([]string{"--forbid=Taskfile.yml", "--tasks=build", "--locked", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	// .mise.toml's lockfile is .mise.lock, so mise.lock doesn't count.
	want := path + ": [settings] locked is not true\n" +
		path + ": lockfile .mise.lock is missing\n" +
		path + `: task "build" is not defined` + "\n" +
		path + `: forbidden file "Taskfile.yml" exists` + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if want := "To fix: " + lockedHint + "; " + taskHint + "; " + forbidHint + ".\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

func TestRunUnreadableFiles(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join("testdata", "missing.toml")
	invalid := filepath.Join("testdata", "invalid.toml")
	clean := filepath.Join("testdata", "inline-tasks.toml")

	code := run([]string{"--tasks=test", missing, invalid, clean}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Errorf("stdout %q, want none", stdout.String())
	}
	// No hint: nothing failed a check.
	lines := strings.Split(stderr.String(), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], missing+": open ") ||
		!strings.HasPrefix(lines[1], invalid+": toml: ") || lines[2] != "" {
		t.Errorf("stderr %q, want the open error and the parse error only", stderr.String())
	}
}

func TestRunNeedsACheck(t *testing.T) {
	for _, args := range [][]string{nil, {"--tasks=,", "--forbid= ", "--project-tasks=,"}, {"--locked=false", "--config-roots=false"}} {
		var stdout, stderr bytes.Buffer

		code := run(append(args, filepath.Join("testdata", "locked.toml")), &stdout, &stderr)

		if code != 2 {
			t.Fatalf("%q: code %d, want 2", args, code)
		}
		if want := "pass at least one check: --locked, --tasks, --project-tasks, --forbid or --config-roots\n"; stderr.String() != want || stdout.String() != "" {
			t.Errorf("%q: stdout %q, stderr %q, want only %q", args, stdout.String(), stderr.String(), want)
		}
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

func TestCheck(t *testing.T) {
	tests := []struct {
		name    string
		fixture string // in testdata/
		files   map[string]fs.FileMode
		policy  policy
		want    []string
	}{
		{
			name: "locked", fixture: "locked.toml", files: map[string]fs.FileMode{"mise.lock": 0o644},
			policy: policy{locked: true},
		},
		{
			name: "locked through a dotted key", fixture: "dotted.toml", files: map[string]fs.FileMode{"mise.lock": 0o644},
			policy: policy{locked: true},
		},
		{
			name: "locked set but no lockfile", fixture: "locked.toml",
			policy: policy{locked: true}, want: []string{"lockfile mise.lock is missing"},
		},
		{
			name: "lockfile but locked unset", fixture: "empty.toml", files: map[string]fs.FileMode{"mise.lock": 0o644},
			policy: policy{locked: true}, want: []string{"[settings] locked is not true"},
		},
		{
			name: "locked as a string", fixture: "locked-string.toml", files: map[string]fs.FileMode{"mise.lock": 0o644},
			policy: policy{locked: true}, want: []string{"[settings] locked is not true"},
		},
		{
			name: "settings and tasks not tables", fixture: "wrong-types.toml", files: map[string]fs.FileMode{"mise.lock": 0o644},
			policy: policy{locked: true, tasks: []string{"build"}},
			want:   []string{"[settings] locked is not true", `task "build" is not defined`},
		},
		{
			name: "lock not checked without --locked", fixture: "not-locked.toml",
			policy: policy{tasks: []string{"x"}}, want: []string{`task "x" is not defined`},
		},
		{
			name: "task tables and entries", fixture: "locked.toml",
			policy: policy{tasks: []string{"build", "lint:go", "lint", "go"}},
			want:   []string{`task "lint" is not defined`, `task "go" is not defined`},
		},
		{
			name: "inline tasks", fixture: "inline-tasks.toml",
			policy: policy{tasks: []string{"test", "fmt", "ci:all", "ci"}},
			want:   []string{`task "ci" is not defined`},
		},
		{
			name: "dotted task", fixture: "dotted.toml",
			policy: policy{tasks: []string{"build"}},
		},
		{
			name: "file tasks in each task directory", fixture: "empty.toml",
			files: map[string]fs.FileMode{
				"mise-tasks/a":            0o755,
				".mise-tasks/b":           0o700,
				"mise/tasks/c":            0o750,
				".mise/tasks/d":           0o705,
				".config/mise/tasks/e":    0o744,
				"mise-tasks/lint/go":      0o755,
				".mise/tasks/x/y/z":       0o755,
				".config/mise/tasks/f:g":  0o755,
				"mise-tasks/only-group-x": 0o755,
			},
			policy: policy{tasks: []string{"a", "b", "c", "d", "e", "lint:go", "x:y:z", "lint", "f:g", "only-group-x"}},
			want:   []string{`task "lint" is not defined`, `task "f:g" is not defined`},
		},
		{
			name: "files that are not tasks", fixture: "empty.toml",
			files: map[string]fs.FileMode{
				"mise-tasks/plain":     0o644,
				".mise/tasks/dir":      fs.ModeDir,
				".mise/tasks/link":     fs.ModeSymlink,
				"tasks/elsewhere":      0o755,
				"mise-tasks/other/sub": 0o755,
			},
			policy: policy{tasks: []string{"plain", "dir", "link", "elsewhere", "sub"}},
			want: []string{
				`task "plain" is not defined`, `task "dir" is not defined`, `task "link" is not defined`,
				`task "elsewhere" is not defined`, `task "sub" is not defined`,
			},
		},
		{
			name: "forbidden files", fixture: "empty.toml",
			files:  map[string]fs.FileMode{"Makefile": 0o644, "scripts": fs.ModeDir, "Justfile": fs.ModeSymlink},
			policy: policy{forbid: []string{"Taskfile.yml", "Makefile", "scripts", "Justfile", "mise.toml"}},
			want: []string{
				`forbidden file "Makefile" exists`, `forbidden file "scripts" exists`,
				`forbidden file "Justfile" exists`, `forbidden file "mise.toml" exists`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := layout(t, tt.fixture, "mise.toml", tt.files)
			findings, err := check(path, tt.policy)
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			var got []string
			for _, f := range findings {
				got = append(got, f.message)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckKinds(t *testing.T) {
	path := layout(t, "empty.toml", "mise.toml", map[string]fs.FileMode{"Makefile": 0o644})

	findings, err := check(path, policy{locked: true, tasks: []string{"a"}, forbid: []string{"Makefile"}})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	want := []kind{lockedKind, lockedKind, taskKind, forbidKind}
	if len(findings) != len(want) {
		t.Fatalf("got %d findings, want %d", len(findings), len(want))
	}
	for i, f := range findings {
		if f.kind != want[i] {
			t.Errorf("finding %d %q kind %d, want %d", i, f.message, f.kind, want[i])
		}
	}
}

const rootsHint = "list each project's directory in the monorepo root's [monorepo] config_roots, and drop entries with no mise config"

// tree writes files into a new directory and returns it. A name ending in /
// makes a directory, and content starting with #! makes an executable file.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := fs.FileMode(0o644)
		if strings.HasPrefix(content, "#!") {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRunMonorepo(t *testing.T) {
	var stdout, stderr bytes.Buffer
	dir := tree(t, map[string]string{
		"mise.toml":              "monorepo_root = true\n[settings]\nlocked = true\n[monorepo]\nconfig_roots = [\"services/*\"]\n",
		"mise.lock":              "",
		"services/api/mise.toml": "",
		"tools/x/mise.toml":      "",
	})
	root := filepath.Join(dir, "mise.toml")
	api := filepath.Join(dir, "services", "api", "mise.toml")
	x := filepath.Join(dir, "tools", "x", "mise.toml")

	code := run([]string{"--locked", "--config-roots", "--tasks=lint", "--project-tasks=build", root, api, x}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
	want := root + `: task "lint" is not defined` + "\n" +
		api + ": lockfile mise.lock is missing\n" +
		api + `: task "build" is not defined` + "\n" +
		x + ": lockfile mise.lock is missing\n" +
		x + `: task "build" is not defined` + "\n" +
		x + ": tools/x is not in [monorepo] config_roots of " + root + "\n"
	if stdout.String() != want {
		t.Errorf("stdout %q, want %q", stdout.String(), want)
	}
	if want := "To fix: " + lockedHint + "; " + taskHint + "; " + rootsHint + ".\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
}

// Each new check is enough on its own.
func TestRunOnlyNewChecks(t *testing.T) {
	dir := tree(t, map[string]string{
		"mise.toml":     "monorepo_root = true\n[monorepo]\nconfig_roots = [\"p\"]\n",
		"p/mise.toml":   "[tasks]\nbuild = \"true\"\n",
		"q/mise.toml":   "",
		"q/mise-tasks/": "",
	})
	for _, args := range [][]string{{"--project-tasks=build"}, {"--config-roots"}} {
		var stdout, stderr bytes.Buffer

		code := run(append(args, filepath.Join(dir, "p", "mise.toml")), &stdout, &stderr)

		if code != 0 || stdout.String() != "" || stderr.String() != "" {
			t.Errorf("%q: code %d, stdout %q, stderr %q; want 0 and no output", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestCheckMonorepo(t *testing.T) {
	const root = "monorepo_root = true\n"
	tests := []struct {
		name   string
		files  map[string]string
		path   string // the config to check, in files
		policy policy
		want   []string // {dir} is the tree's directory
	}{
		{
			name:   "the monorepo root is checked as a root",
			files:  map[string]string{"mise.toml": root + "[monorepo]\nlockfile = true\n"},
			path:   "mise.toml",
			policy: policy{locked: true, tasks: []string{"build"}, projectTasks: []string{"test"}},
			want:   []string{"[settings] locked is not true", "lockfile mise.lock is missing", `task "build" is not defined`},
		},
		{
			name: "a project shares the root's lockfile and locked setting",
			files: map[string]string{
				"mise.toml": root + "[settings]\nlocked = true\n[monorepo]\nlockfile = true\n", "mise.lock": "",
				"services/api/mise.toml": "",
			},
			path: "services/api/mise.toml", policy: policy{locked: true},
		},
		{
			name:   "a project needs its own lockfile when the root keeps none for it",
			files:  map[string]string{"mise.toml": root, "services/api/mise.toml": ""},
			path:   "services/api/mise.toml",
			policy: policy{locked: true},
			want:   []string{"lockfile mise.lock is missing"},
		},
		{
			name:  "a project with its own lockfile",
			files: map[string]string{"mise.toml": root, "services/api/mise.toml": "", "services/api/mise.lock": ""},
			path:  "services/api/mise.toml", policy: policy{locked: true},
		},
		{
			name:   "a project is checked for project tasks, not root tasks",
			files:  map[string]string{"mise.toml": root, "api/mise.toml": "[tasks]\nbuild = \"go build\"\n"},
			path:   "api/mise.toml",
			policy: policy{tasks: []string{"lint"}, projectTasks: []string{"build", "test"}},
			want:   []string{`task "test" is not defined`},
		},
		{
			name: "a project in .mise/config.toml is rooted above .mise",
			files: map[string]string{
				"mise.toml":                       root + "[monorepo]\nconfig_roots = [\"services/api\"]\n",
				"services/api/.mise/config.toml":  "",
				"services/api/mise-tasks/test":    "#!/bin/sh\n",
				"services/api/Makefile":           "",
				"services/api/.mise/Taskfile.yml": "",
			},
			path:   "services/api/.mise/config.toml",
			policy: policy{locked: true, projectTasks: []string{"test"}, forbid: []string{"Makefile", "Taskfile.yml"}, configRoots: true},
			want:   []string{"lockfile .mise/config.lock is missing", `forbidden file "Makefile" exists`},
		},
		{
			name:   "a config.toml outside .mise is rooted where it is",
			files:  map[string]string{"sub/config.toml": "", "sub/Makefile": ""},
			path:   "sub/config.toml",
			policy: policy{forbid: []string{"Makefile"}},
			want:   []string{`forbidden file "Makefile" exists`},
		},
		{
			name: "the nearest monorepo root wins",
			files: map[string]string{
				"mise.toml":       root + "[monorepo]\nconfig_roots = [\"a\"]\n",
				"a/mise.toml":     root + "[monorepo]\nconfig_roots = [\"b/*\"]\n",
				"a/b/c/mise.toml": "",
			},
			path: "a/b/c/mise.toml", policy: policy{configRoots: true, tasks: []string{"t"}},
		},
		{
			name: "a nested monorepo root is a root, not a project",
			files: map[string]string{
				"mise.toml":   root + "[monorepo]\nconfig_roots = [\"x\"]\n",
				"a/mise.toml": root + "[monorepo]\nconfig_roots = [\"b/*\"]\n",
			},
			path:   "a/mise.toml",
			policy: policy{configRoots: true, tasks: []string{"t"}, projectTasks: []string{"p"}},
			want:   []string{`task "t" is not defined`},
		},
		{
			name: "a monorepo root in .mise.toml",
			files: map[string]string{
				".mise.toml": root + "[monorepo]\nconfig_roots = [\"p\"]\n", "p/mise.toml": "", "q/mise.toml": "",
			},
			path: "q/mise.toml", policy: policy{configRoots: true},
			want: []string{"q is not in [monorepo] config_roots of {dir}/.mise.toml"},
		},
		{
			name: "a monorepo root in .mise/config.toml",
			files: map[string]string{
				".mise/config.toml": root + "[monorepo]\nconfig_roots = [\"p\"]\n", "p/mise.toml": "",
			},
			path: "p/mise.toml", policy: policy{configRoots: true},
		},
		{
			name: "monorepo_root must be true",
			files: map[string]string{
				"mise.toml": "monorepo_root = \"true\"\n[monorepo]\nconfig_roots = []\n", "p/mise.toml": "",
			},
			path:   "p/mise.toml",
			policy: policy{configRoots: true, tasks: []string{"y"}, projectTasks: []string{"x"}},
			want:   []string{`task "y" is not defined`},
		},
		{
			name: "entries mise ignores don't list a project",
			files: map[string]string{
				"mise.toml":              root + "[monorepo]\nconfig_roots = [1, \"services/**\", \"/abs\", \"../out\", \"lib/../services/api\"]\n",
				"services/api/mise.toml": "",
			},
			path: "services/api/mise.toml", policy: policy{configRoots: true},
			want: []string{"services/api is not in [monorepo] config_roots of {dir}/mise.toml"},
		},
		{
			name: "an entry after one mise ignores still counts",
			files: map[string]string{
				"mise.toml":              root + "[monorepo]\nconfig_roots = [\"services/**\", \"services/*\"]\n",
				"services/api/mise.toml": "",
			},
			path: "services/api/mise.toml", policy: policy{configRoots: true},
		},
		{
			name: "an entry is cleaned before it is matched",
			files: map[string]string{
				"mise.toml": root + "[monorepo]\nconfig_roots = [\"./svc/\"]\n", "svc/mise.toml": "",
			},
			path: "svc/mise.toml", policy: policy{configRoots: true},
		},
		{
			name: "the root skips entries mise ignores and globs",
			files: map[string]string{
				"mise.toml":     root + "[monorepo]\nconfig_roots = [1, \"/abs\", \"../out\", \"lib/../x\", \"glob/*\", \"one?\", \"[ab]\", \"./svc/\"]\n",
				"svc/mise.toml": "",
			},
			path: "mise.toml", policy: policy{configRoots: true},
		},
		{
			name: "the root finds entries with no mise config",
			files: map[string]string{
				"mise.toml":                  root + "[monorepo]\nconfig_roots = [\"has-config\", \"tasks-only\", \"dot-mise\", \"empty\", \"missing\"]\n",
				"has-config/mise.toml":       "",
				"tasks-only/mise-tasks/":     "",
				"dot-mise/.mise/config.toml": "",
				"empty/":                     "",
			},
			path: "mise.toml", policy: policy{configRoots: true},
			want: []string{
				`[monorepo] config_roots entry "empty" has no mise config`,
				`[monorepo] config_roots entry "missing" has no mise config`,
			},
		},
		{
			name:  "config_roots isn't checked without --config-roots",
			files: map[string]string{"mise.toml": root, "p/mise.toml": ""},
			path:  "p/mise.toml", policy: policy{},
		},
		{
			name:   "a project with no config_roots at all",
			files:  map[string]string{"mise.toml": root + "monorepo = 1\n", "p/mise.toml": ""},
			path:   "p/mise.toml",
			policy: policy{locked: true, configRoots: true},
			want:   []string{"lockfile mise.lock is missing", "p is not in [monorepo] config_roots of {dir}/mise.toml"},
		},
		{
			name:   "config_roots that isn't a list",
			files:  map[string]string{"mise.toml": root + "[monorepo]\nconfig_roots = \"p\"\n", "p/mise.toml": ""},
			path:   "p/mise.toml",
			policy: policy{configRoots: true},
			want:   []string{"p is not in [monorepo] config_roots of {dir}/mise.toml"},
		},
		{
			name:   "--config-roots outside a monorepo",
			files:  map[string]string{"p/mise.toml": ""},
			path:   "p/mise.toml",
			policy: policy{configRoots: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := tree(t, tt.files)
			findings, err := check(filepath.Join(dir, filepath.FromSlash(tt.path)), tt.policy)
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			var got, want []string
			for _, f := range findings {
				got = append(got, f.message)
			}
			for _, w := range tt.want {
				want = append(want, strings.ReplaceAll(w, "{dir}", dir))
			}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestCheckRootsKind(t *testing.T) {
	dir := tree(t, map[string]string{"mise.toml": "monorepo_root = true\n", "p/mise.toml": ""})

	findings, err := check(filepath.Join(dir, "p", "mise.toml"), policy{configRoots: true})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(findings) != 1 || findings[0].kind != rootsKind {
		t.Errorf("got %v, want one config_roots finding", findings)
	}
}

func TestCheckInvalidConfigAbove(t *testing.T) {
	dir := tree(t, map[string]string{"mise.toml": "[x\n", "p/mise.toml": ""})

	_, err := check(filepath.Join(dir, "p", "mise.toml"), policy{locked: true})

	if want := filepath.Join(dir, "mise.toml") + ": toml: "; err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("err %v, want one starting %q", err, want)
	}
}
