// Command require-gate-job fails when a pull request workflow's gate job, the
// one aggregating check a branch ruleset requires, does not need every other
// job. A job left out of the gate's needs never blocks a merge: the ruleset only
// waits for the gate, and the gate doesn't wait for that job.
//
// --job names the gate and is required. For each workflow triggered by
// pull_request or pull_request_target, the hook checks that:
//
//   - the gate job exists;
//   - its needs lists every other job, except jobs that wait for the gate
//     themselves, directly or through other jobs (needing them would be a
//     cycle);
//   - its if: contains always() or !cancelled(), so it still runs, and
//     reports, when a needed job fails or is skipped;
//   - each job named in --after-gate that the workflow has lists the gate in
//     its needs.
//
// Other workflows are skipped. A needs set through an expression (${{ ... }})
// can't be resolved, so it gets a warning and doesn't fail the hook. A job
// whose key line ends in `# require-gate-job: allow` is exempt, and a marker
// that exempts nothing fails the hook.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
