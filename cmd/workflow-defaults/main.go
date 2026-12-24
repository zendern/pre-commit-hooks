// Command workflow-defaults fails when a pull request workflow is missing a
// workflow-level default that the repository opts into. Each check has its own
// flag, and at least one is required:
//
//   - --empty-permissions: top-level permissions must be {}, so each job
//     grants its GITHUB_TOKEN only the scopes it needs.
//   - --concurrency: top-level concurrency must set cancel-in-progress: true,
//     so a new push cancels the run still going for the same pull request.
//   - --pr-types=type,...: the pull_request and pull_request_target triggers
//     must run on every listed activity type. Without types: GitHub runs them
//     only on opened, synchronize and reopened.
//
// Only workflows triggered by pull_request or pull_request_target are checked.
// A cancel-in-progress set through an expression (${{ ... }}) can't be resolved,
// so it gets a warning and doesn't fail the hook. A file whose on: line ends in
// `# workflow-defaults: allow` is skipped; the same marker on the permissions:,
// concurrency:, pull_request: or pull_request_target: line exempts that check.
// A marker that exempts nothing fails the hook.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
