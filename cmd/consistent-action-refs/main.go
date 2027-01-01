// Command consistent-action-refs fails when a repository uses the actions of
// one owner/repo at more than one version, such as actions/checkout@v4 in one
// workflow and actions/checkout@v5 in another. Workflows drift that way when an action is
// bumped in one file and not the rest.
//
// It reads every `uses:` in the repository's workflows (.github/workflows) and
// composite actions (.github/actions/**/action.yml), plus any files it is
// given: steps and reusable-workflow calls in workflows, and steps in
// composite actions' action.yml. Local actions (./...), Docker images (docker://...) and actions in
// the same repository ($/...) have no version to compare, so they are skipped.
// A `uses:` whose line ends in `# consistent-action-refs: allow` is left out,
// and the hook fails when that marker's version matches every other use.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
