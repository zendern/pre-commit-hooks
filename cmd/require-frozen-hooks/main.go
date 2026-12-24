// Command require-frozen-hooks fails when a .pre-commit-config.yaml uses a
// remote hook repository that isn't frozen: its rev must be a full commit SHA
// with the tag it came from in a `# frozen: <tag>` comment, as
// `prek autoupdate --freeze` and `pre-commit autoupdate --freeze` write it.
//
// It reads only the config, so it works offline, and it doesn't check that the
// SHA and the tag match. local, meta and builtin repos have no rev and are
// skipped.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
