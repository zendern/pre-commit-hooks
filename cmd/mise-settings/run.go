package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// taskDirs are the directories, relative to a config file, where mise looks for
// file tasks by default.
var taskDirs = []string{"mise-tasks", ".mise-tasks", "mise/tasks", ".mise/tasks", ".config/mise/tasks"}

// policy is what the flags ask for.
type policy struct {
	locked bool
	tasks  []string
	forbid []string
}

// kind says which check a finding comes from, to pick the hints.
type kind int

const (
	lockedKind kind = iota
	taskKind
	forbidKind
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
}

// run checks each mise config in args and returns the exit code: 0 when every
// check passes, 1 when one fails or a file can't be read or parsed, 2 for a bad
// or missing flag.
func run(args []string, stdout, stderr io.Writer) int {
	var p policy
	flags := flag.NewFlagSet("mise-settings", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.BoolVar(&p.locked, "locked", false, "require [settings] locked = true and a lockfile")
	flags.Func("tasks", "comma-separated tasks that must be defined", appendList(&p.tasks))
	flags.Func("forbid", "comma-separated files that must not exist beside the config", appendList(&p.forbid))
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if !p.locked && len(p.tasks) == 0 && len(p.forbid) == 0 {
		_, _ = fmt.Fprintln(stderr, "pass at least one check: --locked, --tasks or --forbid")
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
	for _, k := range []kind{lockedKind, taskKind, forbidKind} {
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
// the lock setting, the lockfile, each task, each forbidden file.
func check(path string, p policy) ([]finding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)

	var findings []finding
	if p.locked {
		settings, _ := doc["settings"].(map[string]any)
		if settings["locked"] != true {
			findings = append(findings, finding{lockedKind, "[settings] locked is not true"})
		}
		lock := strings.TrimSuffix(filepath.Base(path), ".toml") + ".lock"
		if !exists(filepath.Join(dir, lock)) {
			findings = append(findings, finding{lockedKind, fmt.Sprintf("lockfile %s is missing", lock)})
		}
	}
	tasks, _ := doc["tasks"].(map[string]any)
	for _, name := range p.tasks {
		if _, ok := tasks[name]; !ok && !fileTask(dir, name) {
			findings = append(findings, finding{taskKind, fmt.Sprintf("task %q is not defined", name)})
		}
	}
	for _, name := range p.forbid {
		if exists(filepath.Join(dir, name)) {
			findings = append(findings, finding{forbidKind, fmt.Sprintf("forbidden file %q exists", name)})
		}
	}
	return findings, nil
}

// fileTask reports whether a task is an executable file in one of mise's task
// directories beside a config. A task a:b is the file a/b.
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
