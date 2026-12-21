// Command mise-settings checks that a mise.toml follows a repository's
// conventions. Each check is opt-in through a flag, and at least one is needed:
//
//   - --locked: [settings] locked = true is set, and the lockfile (mise.lock
//     beside mise.toml, .mise.lock beside .mise.toml) exists.
//   - --tasks=name,...: each task is defined in the file, as [tasks.<name>] or
//     an entry of [tasks], or as an executable file task in one of mise's task
//     directories beside it.
//   - --forbid=file,...: none of these files exists beside it, such as a
//     Makefile or Taskfile.yml the repository has replaced with mise tasks.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
