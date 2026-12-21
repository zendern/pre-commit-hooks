package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// configNames are the mise config files a directory can own, relative to it.
// That directory is the file's config root.
var configNames = []string{"mise.toml", ".mise.toml", filepath.Join(".mise", "config.toml")}

// taskDirs are the directories, relative to a config root, where mise looks for
// file tasks by default.
var taskDirs = []string{"mise-tasks", ".mise-tasks", "mise/tasks", ".mise/tasks", ".config/mise/tasks"}

// policy is what the flags ask for.
type policy struct {
	locked       bool
	tasks        []string
	projectTasks []string
	forbid       []string
	configRoots  bool
}

// kind says which check a finding comes from, to pick the hints.
type kind int

const (
	lockedKind kind = iota
	taskKind
	forbidKind
	rootsKind
)

// finding is one way a file breaks the policy.
type finding struct {
	kind    kind
	message string
}

// hints are what to do about each kind of finding, joined into one line.
var hints = map[kind]string{
	lockedKind: "set locked = true under [settings] and create the lockfile with `mise lock`",
	taskKind:   "define each missing task",
	forbidKind: "remove each forbidden file",
	rootsKind:  "list each project's directory in the monorepo root's [monorepo] config_roots, and drop entries with no mise config",
}

// run checks each mise config in args and returns the exit code: 0 when every
// check passes, 1 when one fails or a file can't be read or parsed, 2 for a bad
// or missing flag.
func run(args []string, stdout, stderr io.Writer) int {
	var p policy
	flags := flag.NewFlagSet("mise-settings", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.BoolVar(&p.locked, "locked", false, "require [settings] locked = true and a lockfile")
	flags.Func("tasks", "comma-separated tasks a root config must define", appendList(&p.tasks))
	flags.Func("project-tasks", "comma-separated tasks each monorepo project must define", appendList(&p.projectTasks))
	flags.Func("forbid", "comma-separated files that must not exist beside the config", appendList(&p.forbid))
	flags.BoolVar(&p.configRoots, "config-roots", false, "require [monorepo] config_roots to list every project")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if !p.locked && len(p.tasks) == 0 && len(p.projectTasks) == 0 && len(p.forbid) == 0 && !p.configRoots {
		_, _ = fmt.Fprintln(stderr, "pass at least one check: --locked, --tasks, --project-tasks, --forbid or --config-roots")
		return 2
	}

	failed := false
	failedKinds := map[kind]bool{}
	for _, path := range flags.Args() {
		findings, err := check(path, p)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		for _, f := range findings {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", path, f.message)
			failedKinds[f.kind] = true
			failed = true
		}
	}
	if !failed {
		return 0
	}
	var todo []string
	for _, k := range []kind{lockedKind, taskKind, forbidKind, rootsKind} {
		if failedKinds[k] {
			todo = append(todo, hints[k])
		}
	}
	if len(todo) > 0 {
		_, _ = fmt.Fprintf(stderr, "To fix: %s.\n", strings.Join(todo, "; "))
	}
	return 1
}

// appendList is a flag.Func that adds each comma-separated item of a value to
// dst, so a flag can be given a list, be repeated, or both.
func appendList(dst *[]string) func(string) error {
	return func(v string) error {
		for item := range strings.SplitSeq(v, ",") {
			if item = strings.TrimSpace(item); item != "" {
				*dst = append(*dst, item)
			}
		}
		return nil
	}
}

// check returns every way one config file breaks the policy, in flag order:
// the lock setting, the lockfile, each task, each forbidden file, then the
// monorepo's config_roots.
//
// A config under a monorepo root (the nearest directory above it, or its own,
// whose config sets monorepo_root = true) belongs to a project when its config
// root is not the monorepo root itself. A project is checked for
// --project-tasks instead of --tasks, inherits [settings] locked from the root,
// and needs no lockfile of its own when the root sets [monorepo] lockfile =
// true. Any other config, the monorepo root included, is checked as a root.
func check(path string, p policy) ([]finding, error) {
	doc, err := readConfig(path)
	if err != nil {
		return nil, err
	}
	root := configRoot(path)
	mono, err := findMonorepo(root)
	if err != nil {
		return nil, err
	}
	project := mono != nil && mono.dir != root

	var findings []finding
	if p.locked {
		settings, _ := doc["settings"].(map[string]any)
		if !project && settings["locked"] != true {
			findings = append(findings, finding{lockedKind, "[settings] locked is not true"})
		}
		lock := strings.TrimSuffix(path, ".toml") + ".lock"
		if (!project || !mono.sharedLockfile()) && !exists(lock) {
			rel, _ := filepath.Rel(root, lock)
			findings = append(findings, finding{lockedKind, fmt.Sprintf("lockfile %s is missing", rel)})
		}
	}
	names := p.tasks
	if project {
		names = p.projectTasks
	}
	tasks, _ := doc["tasks"].(map[string]any)
	for _, name := range names {
		if _, ok := tasks[name]; !ok && !fileTask(root, name) {
			findings = append(findings, finding{taskKind, fmt.Sprintf("task %q is not defined", name)})
		}
	}
	for _, name := range p.forbid {
		if exists(filepath.Join(root, name)) {
			findings = append(findings, finding{forbidKind, fmt.Sprintf("forbidden file %q exists", name)})
		}
	}
	if p.configRoots && mono != nil {
		findings = append(findings, mono.rootsFindings(root, project)...)
	}
	return findings, nil
}

// readConfig parses one mise config file.
func readConfig(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// configRoot is the directory that owns a config file: the one it sits in, or
// for .mise/config.toml the one above .mise.
func configRoot(path string) string {
	dir := filepath.Dir(path)
	if filepath.Base(path) == "config.toml" && filepath.Base(dir) == ".mise" {
		return filepath.Dir(dir)
	}
	return dir
}

// monorepo is the root config that sets monorepo_root = true, and the directory
// that owns it.
type monorepo struct {
	dir  string
	path string
	doc  map[string]any
}

// findMonorepo returns the nearest monorepo root at or above dir, as mise picks
// it when roots nest, or nil when there is none. The search stops at the top
// of the path it is given, so a relative path never leaves the directory the
// hook runs in.
func findMonorepo(dir string) (*monorepo, error) {
	for {
		for _, name := range configNames {
			path := filepath.Join(dir, name)
			doc, err := readConfig(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if doc["monorepo_root"] == true {
				return &monorepo{dir: dir, path: path, doc: doc}, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, nil
		}
		dir = parent
	}
}

// section is the root config's [monorepo] table.
func (m *monorepo) section() map[string]any {
	s, _ := m.doc["monorepo"].(map[string]any)
	return s
}

// sharedLockfile reports whether the root keeps one lockfile for every project.
func (m *monorepo) sharedLockfile() bool {
	return m.section()["lockfile"] == true
}

// entries are the root's config_roots that mise uses: each is a path relative
// to the root, or a single-level glob. Like mise, it skips entries that aren't
// strings and ones with a recursive **, an absolute path or a .. segment.
func (m *monorepo) entries() []string {
	list, _ := m.section()["config_roots"].([]any)
	var all []string
	for _, item := range list {
		e, ok := item.(string)
		if !ok || strings.Contains(e, "**") || path.IsAbs(e) || slices.Contains(strings.Split(e, "/"), "..") {
			continue
		}
		all = append(all, path.Clean(e))
	}
	return all
}

// rootsFindings checks config_roots from one config's side. A project's own
// directory must match an entry, since mise doesn't look for projects that
// aren't listed. The root checks that each plain entry, one without a glob,
// has a mise config or task directory, since mise skips one that doesn't.
func (m *monorepo) rootsFindings(root string, project bool) []finding {
	if project {
		rel, _ := filepath.Rel(m.dir, root)
		rel = filepath.ToSlash(rel)
		listed := slices.ContainsFunc(m.entries(), func(e string) bool {
			ok, _ := path.Match(e, rel)
			return ok
		})
		if listed {
			return nil
		}
		return []finding{{rootsKind, fmt.Sprintf("%s is not in [monorepo] config_roots of %s", rel, m.path)}}
	}
	var findings []finding
	for _, e := range m.entries() {
		if strings.ContainsAny(e, "*?[") || ownsConfig(filepath.Join(m.dir, filepath.FromSlash(e))) {
			continue
		}
		findings = append(findings, finding{rootsKind, fmt.Sprintf("[monorepo] config_roots entry %q has no mise config", e)})
	}
	return findings
}

// ownsConfig reports whether a directory has a mise config file or one of
// mise's task directories, which is what makes it a config root.
func ownsConfig(dir string) bool {
	has := func(name string) bool { return exists(filepath.Join(dir, name)) }
	return slices.ContainsFunc(configNames, has) || slices.ContainsFunc(taskDirs, has)
}

// fileTask reports whether a task is an executable file in one of mise's task
// directories under a config root. A task a:b is the file a/b.
func fileTask(dir, name string) bool {
	rel := filepath.Join(strings.Split(name, ":")...)
	for _, d := range taskDirs {
		info, err := os.Stat(filepath.Join(dir, d, rel))
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

// exists reports whether anything, a broken link included, is at path.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}
