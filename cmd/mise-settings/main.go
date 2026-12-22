// Command mise-settings checks that a mise config (mise.toml, .mise.toml or
// .mise/config.toml) follows a repository's conventions. Each check is opt-in
// through a flag, and at least one is needed:
//
//   - --locked: [settings] locked = true is set, and the lockfile beside the
//     config (mise.lock beside mise.toml) exists.
//   - --tasks=name,...: each task is defined in a root config, as
//     [tasks.<name>] or an entry of [tasks], or as an executable file task in
//     one of mise's task directories under its config root.
//   - --project-tasks=name,...: the same, for each monorepo project config.
//   - --forbid=file,...: none of these files exists in the config root, such as
//     a Makefile or Taskfile.yml the repository has replaced with mise tasks.
//   - --config-roots: a monorepo root's [monorepo] config_roots lists every
//     project, and each plain entry has a mise config.
//
// A config under the nearest monorepo root (monorepo_root = true) is a project:
// it inherits [settings] locked, shares the root's lockfile when [monorepo]
// lockfile = true, and is checked for --project-tasks instead of --tasks.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
