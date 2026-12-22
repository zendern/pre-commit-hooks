// Command allowed-runners fails when a GitHub Actions workflow runs a job on a
// runner label, or in a runner group, that --allow doesn't list. It keeps a
// repository on the runner images it chose: a new label (a newer image, the
// other architecture, a larger runner) has to be added to the list on purpose.
//
// It reads jobs.<id>.runs-on in every form: a label, a list of labels, or a
// {group, labels} object. Labels set through an expression (${{ ... }}) can't be
// resolved, so they get a warning and don't fail the hook. A label whose line
// ends in `# allowed-runners: allow` is exempt, and a marker that exempts
// nothing fails the hook.
package main

import "os"

// main only wires the process to run, which holds the logic and the tests.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
