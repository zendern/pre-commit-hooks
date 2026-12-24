// Command require-hooks fails when a .pre-commit-config.yaml is missing hooks
// the repository is meant to run.
//
// What is required comes from presets (--preset=base,go,...), which combine,
// and from hook ids named with --ids. A preset requirement can list
// alternatives, such as gitleaks or trufflehog, and any one of them satisfies
// it. --skip drops every requirement that names a hook id, for a repository
// that has a reason not to run it.
//
// A hook counts wherever it is declared: a remote repo, local, builtin or meta,
// at any stage. The presets are in presets.yaml beside this file.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
