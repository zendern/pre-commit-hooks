# pre-commit-hooks

[![ci](https://github.com/zendern/pre-commit-hooks/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/zendern/pre-commit-hooks/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go_1.27-00ADD8?logo=go&logoColor=white)](https://go.dev) [![pre-commit](https://img.shields.io/badge/pre--commit-hooks-FAB040?logo=precommit&logoColor=white)](https://pre-commit.com) [![prek](https://img.shields.io/badge/prek-enabled-DE611A?logo=precommit&logoColor=white)](https://github.com/j178/prek) [![mise](https://img.shields.io/badge/mise-enabled-00ACC1)](https://mise.jdx.dev) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)


Shared [pre-commit](https://pre-commit.com) hooks.


They use the standard `.pre-commit-hooks.yaml` format, so they run under
pre-commit or [prek](https://prek.j178.dev) alike.

## Contents

- [Usage](#usage)
- [Hooks](#hooks)
  - [GitHub Actions](#github-actions)
    - [Warnings](#warnings)
    - [Allow markers](#allow-markers): a marker that exempts nothing fails the hook
    - [Failure examples](#failure-examples): what each hook prints when it fails
    - [`no-latest-runners`](#no-latest-runners): pin runner labels instead of `*-latest`
    - [`require-timeouts`](#require-timeouts): require `timeout-minutes` on jobs (and steps)
    - [`require-runner-arch`](#require-runner-arch): require one CPU architecture for runners
    - [`workflow-defaults`](#workflow-defaults): opt-in defaults for pull request workflows (permissions, concurrency, trigger types)
    - [`consistent-action-refs`](#consistent-action-refs): one version per action repository
    - [`allowed-runners`](#allowed-runners): allow only the runner labels you list
    - [`require-gate-job`](#require-gate-job): the gate job needs every other job and runs when one fails
    - [Workflow lockfile (`gh-actions-lock`)](#workflow-lockfile-gh-actions-lock): hooks that run GitHub's `gh-actions-lock` CLI
      - [`gh-actions-lock-verify-local`](#gh-actions-lock-verify-local): every action has a lockfile entry (offline, on commit)
      - [`gh-actions-lock-verify`](#gh-actions-lock-verify): the lockfile matches GitHub (manual stage, for CI)
  - [mise](#mise)
    - [`mise-settings`](#mise-settings): opt-in checks on mise configs (locked tools, required tasks, forbidden files, monorepo `config_roots`)
  - [pre-commit config](#pre-commit-config)
    - [`require-hooks`](#require-hooks): require hooks in `.pre-commit-config.yaml`, from layered presets
    - [`require-frozen-hooks`](#require-frozen-hooks): require a commit SHA and a `# frozen: <tag>` comment on every remote hook
  - [Git](#git)
    - [`verify-commits`](#verify-commits): fail a push that sends an unsigned commit (pre-push)
- [Development](#development)
  - [Releases](#releases)

## Usage

In `.pre-commit-config.yaml`:

```yaml
repos:
  - repo: https://github.com/zendern/pre-commit-hooks
    rev: <full commit sha>  # frozen: v1.1.0
    hooks:
      - id: no-latest-runners
      - id: require-timeouts
      - id: require-runner-arch
        args: [--arch=arm64]
      - id: mise-settings
        args: [--locked]
      - id: workflow-defaults
        args: [--empty-permissions, --concurrency]
      - id: consistent-action-refs
      - id: allowed-runners
        args: ["--allow=ubuntu-26.04-arm,ubuntu-slim"]
      - id: require-gate-job
        args: [--job=ci]
      - id: require-hooks
        args: ["--preset=base,github-actions,go"]
      - id: require-frozen-hooks
      - id: gh-actions-lock-verify-local
      - id: gh-actions-lock-verify # manual stage: run in CI with GH_TOKEN
      - id: verify-commits # pre-push stage: install with `prek install -t pre-push`
```

> [!NOTE]
> Suggestion:  Freeze `rev` to a commit SHA (`prek autoupdate --freeze` or
> `pre-commit autoupdate --freeze`); You can also use Renovate's pre-commit manager to bump it.

The hooks are Go programs (`language: golang`). pre-commit and prek build them
with `go install` on first use, and download a Go toolchain if none is
installed.

## Hooks

### GitHub Actions

These hooks check workflow files in `.github/workflows/`
(`consistent-action-refs` also reads composite actions in `.github/actions/`).

Runner labels are compared without regard to case, as
[GitHub does](https://docs.github.com/en/actions/how-tos/manage-runners/self-hosted-runners/apply-labels).

All of them follow [YAML anchors and aliases](https://docs.github.com/en/actions/reference/workflows-and-actions/reusing-workflow-configurations)
(`&name` / `*name`), which GitHub Actions supports, wherever a value can be
one: a reused job (`alt-test: *base_job`), `runs-on`, its labels, `steps`, a
step, or `timeout-minutes`. A finding about an aliased value is reported where
it is used: the job's key for a reused job, otherwise the alias's line. An
allow marker on the anchored value covers every use of it; one on an alias's
line covers that use only. Merge keys (`<<: *name`) are not followed: GitHub
does not support them.

#### Warnings

Some things a hook can't check, such as a label set through an expression. It
prints a warning with the file and line, and doesn't fail because of it:

```
.github/workflows/ci.yml:12: warning: job "build" runs on "${{ matrix.os }}", an expression this hook can't check
```

pre-commit and prek only have pass or fail, and hide a passing hook's output, so
these hooks set `verbose: true`. To silence warnings:

- One job or step: use the hook's allow marker, described under each hook.
- A whole hook: set `verbose: false` on it in your `.pre-commit-config.yaml`.

#### Allow markers

Each of these hooks has an allow marker, `# <hook>: allow`, that exempts the
line it is on; what it covers is described under each hook. A hook still checks
a marked line, and fails when the marker exempts nothing:

```
.github/workflows/ci.yml:12: "# require-runner-arch: allow" is not needed
```

Once the rules change (another label allowed, an action bumped everywhere), a
marker left behind would hide whatever goes wrong on that line next. A marker is
needed when it drops a finding or a warning under the hook's current arguments,
so one for a check that isn't selected, such as a step's `require-timeouts`
marker without `--steps`, is reported too. A marker on a line the hook doesn't
look at is never seen, so it isn't reported either.

#### Failure examples

What each hook prints when it fails: a line per finding, with the file and line,
then how to fix it.

[`no-latest-runners`](#no-latest-runners):

```
.github/workflows/ci.yml:11: job "lint" runs on "ubuntu-latest"
Pin runner labels to a version (e.g. ubuntu-24.04) instead of *-latest.
```

[`require-timeouts`](#require-timeouts):

```
.github/workflows/ci.yml:10: job "lint" has no timeout-minutes
Set timeout-minutes so a hung run is cancelled before GitHub's 6-hour default.
```

[`require-runner-arch`](#require-runner-arch) with `--arch=arm64`:

```
.github/workflows/release.yml:10: job "release" runs on "ubuntu-24.04"
Use an arm64 runner label (e.g. ubuntu-24.04-arm), or put `# require-runner-arch: allow` on the runs-on line of a job that has to stay on another architecture.
```

[`workflow-defaults`](#workflow-defaults) with `--empty-permissions`,
`--concurrency` and `--pr-types=ready_for_review`. A finding about a key the
workflow doesn't have is reported on line 1:

```
.github/workflows/ci.yml:6: top-level permissions is not {}
.github/workflows/ci.yml:1: no top-level concurrency
.github/workflows/ci.yml:4: pull_request types do not include ready_for_review
Set top-level permissions: {} so each job grants its token only the scopes it needs.
Set top-level concurrency with cancel-in-progress: true so a new push cancels the pull request's run that is still going.
List every activity type the workflow needs under the trigger's types; without types, GitHub runs it only on opened, synchronize and reopened.
```

[`consistent-action-refs`](#consistent-action-refs). Every use is reported, and
the repository is named when its actions were compared with each other:

```
.github/workflows/ci.yml:13: actions/checkout@v4 also used at v5
.github/workflows/ci.yml:14: octo-org/shared/setup@v1 also used at v2 (octo-org/shared)
.github/workflows/ci.yml:15: octo-org/shared/checks@v2 also used at v1 (octo-org/shared)
.github/workflows/release.yml:13: actions/checkout@v5 also used at v4
Pin all the actions of one repository to one version, or put `# consistent-action-refs: allow` on a uses: line that has to differ.
```

[`allowed-runners`](#allowed-runners) with `--allow=ubuntu-24.04-arm`:

```
.github/workflows/release.yml:10: job "release" runs on "ubuntu-24.04", not an allowed label
Allowed runners: ubuntu-24.04-arm. Use one of them, add the label to --allow, or put `# allowed-runners: allow` on the runs-on line of a job that has to run elsewhere.
```

[`require-gate-job`](#require-gate-job) with `--job=ci`:

```
.github/workflows/ci.yml:10: job "lint" is not in "ci" needs
A job left out of the gate's needs never blocks a merge: the ruleset waits only for the gate.
```

[`gh-actions-lock-verify-local`](#gh-actions-lock-verify-local):

```
1 of 2 workflows failed: 1 not-pinned
Run without --verify-local to resolve and pin missing actions.
```

[`gh-actions-lock-verify`](#gh-actions-lock-verify):

```
1 of 2 workflows failed
✗ Pinned commit not in upstream history actions/create-github-app-token@v3.3.0
  locked commit 64ab729a6294 is not in actions/create-github-app-token's history: it was force-pushed away, or the lockfile was edited; v3.3.0 currently points at 64ab729a6294
  ! verify it, then run `gh actions-lock --accept-moved`
  ↳ .github/workflows/ruleset-drift.yml
```

#### `no-latest-runners`

Fails when a workflow job runs on a floating runner label such as
`ubuntu-latest`, `macos-latest` or `windows-latest`. GitHub repoints those
labels to new images (ex. `ubuntu-latest` moved to Ubuntu 26 starting on 2026-10-19), so
an unpinned job changes OS without a commit potentially breaking builds since underlying tooling changes.

Pin a version instead:
`ubuntu-24.04`, `ubuntu-24.04-arm`, `macos-15`, ...

It parses each workflow and reads `jobs.<id>.runs-on` in every form: a label, a
list of labels, or a `group`/`labels` object.

Labels set through an expression (`runs-on: ${{ matrix.os }}`) can't be resolved,
so they get a [warning](#warnings).

##### Exclusions

- One job: put `# no-latest-runners: allow` on its `runs-on` line (or on a
  list item's line).

  ```yaml
  runs-on: ubuntu-latest # no-latest-runners: allow
  ```

- Whole files: add `exclude:` to the hook in your `.pre-commit-config.yaml`.

  ```yaml
      hooks:
        - id: no-latest-runners
          exclude: ^\.github/workflows/experimental\.yml$
  ```

#### `require-timeouts`

Fails when a workflow job has no `timeout-minutes`. Without one, GitHub lets a
hung job run for 360 minutes (6 hours) before it cancels it, holding a runner
and billing minutes the whole time.

```yaml
jobs:
  build:
    runs-on: ubuntu-24.04
    timeout-minutes: 15
```

Jobs that call a reusable workflow (`jobs.<id>.uses`) are skipped: GitHub
doesn't accept `timeout-minutes` there, so the called workflow's own jobs need
it.

Timeouts set through an expression (`timeout-minutes: ${{ inputs.timeout }}`)
can't be resolved, so they get a [warning](#warnings). They count as set, and
they are skipped when step and job timeouts are compared. If one resolves to an
empty or oversized value at run time, the hook can't catch it.

##### Steps

A job's timeout already caps its steps. To also require `timeout-minutes` on
every step, pass `--steps`:

```yaml
    hooks:
      - id: require-timeouts
        args: [--steps]
```

```
.github/workflows/ci.yml:20: step "Build" in job "build" has no timeout-minutes
```

Steps are named by `name`, then `id`, then `uses`, else their position (`#2`).

With `--steps`, a step's timeout must also be below its job's. GitHub cancels
the job first, so a step timeout at or above the job's can never fire. Only
plain numbers are compared (see the warning above).

```
.github/workflows/ci.yml:20: step "Test" timeout-minutes 45 is not below job "build" timeout-minutes 30
```

Step timeouts may add up to more than the job's. Each one caps a single step's
worst case, and the job timeout caps the whole run.

##### Exclusions

- One job or step: put `# require-timeouts: allow` on its first line. On a job,
  this exempts its steps too.

  ```yaml
  jobs:
    soak: # require-timeouts: allow
      runs-on: ubuntu-24.04
      steps:
        - name: Soak test # require-timeouts: allow
          run: ./soak.sh
  ```

- Whole files: add `exclude:` to the hook in your `.pre-commit-config.yaml`.

#### `require-runner-arch`

Fails when a workflow job runs on a different CPU architecture from the one you
require. `--arch` is required, and takes `arm64` or `x64`.

```yaml
    hooks:
      - id: require-runner-arch
        args: [--arch=arm64]
```

A standard arm64 Linux runner costs $0.005 per minute against $0.006 for x64, so
`--arch=arm64` makes included usage in a private repository last 20% longer. See
GitHub's [runner pricing](https://docs.github.com/en/billing/reference/actions-runner-pricing).
`--arch=x64` suits a project that ships amd64 and wants its CI to match.

The hook knows GitHub's own runner labels:

| Label | Architecture |
| --- | --- |
| `ubuntu-*-arm`, `windows-*-arm` | arm64 |
| other `ubuntu-*`, `windows-*` | x64 |
| `macos-*-intel`, `macos-*-large`, `macos-13` | x64 |
| other `macos-*` | arm64 |

It can't tell the architecture of any other label, so by default a job with only
those labels, or with the `self-hosted` label, passes with a
[warning](#warnings).

Labels set through an expression (`runs-on: ${{ matrix.os }}`) can't be resolved,
so they get a warning too, even with `--custom-label-matcher` set.

##### Custom runners

If you have larger or self-hosted runners with your own labels, tell the hook
which ones are on the required architecture with a
[Go regular expression](https://pkg.go.dev/regexp/syntax):

```yaml
    hooks:
      - id: require-runner-arch
        args: [--arch=arm64, --custom-label-matcher=^arc-arm-]
```

The expression is searched for in each label, so anchor it. It ignores case,
because GitHub's labels do. With this flag set:

- A job passes when any of its labels matches.
- A job with only custom labels fails when none of them match, and self-hosted
  jobs no longer just warn.

##### Exclusions

Some jobs have to stay on another architecture, such as one that builds
`linux/amd64` images without emulation.

- One job: put `# require-runner-arch: allow` on its `runs-on` line (or on a
  list item's line).

  ```yaml
  runs-on: ubuntu-24.04 # require-runner-arch: allow
  ```

  `ubuntu-slim`, GitHub's single-CPU runner for light jobs, is x64 only, so a
  repository that requires arm64 marks each job that uses it:

  ```yaml
  runs-on: ubuntu-slim # require-runner-arch: allow
  ```

- Whole files: add `exclude:` to the hook in your `.pre-commit-config.yaml`.

#### `workflow-defaults`

Fails when a pull request workflow is missing a workflow-level default that you
opt into. Each check has its own flag, and at least one is required:

```yaml
    hooks:
      - id: workflow-defaults
        args: [--empty-permissions, --concurrency, "--pr-types=opened,synchronize,reopened,ready_for_review"]
```

Quote a flag that holds commas: in a YAML flow list, a bare comma starts the
next argument.

Only workflows triggered by `pull_request` or `pull_request_target` are
checked; `on:` can be an event, a list of events or a mapping.

| Flag | Requires | Why |
| --- | --- | --- |
| `--empty-permissions` | top-level `permissions: {}` | The `GITHUB_TOKEN` gets no scopes by default, so each job grants only what it needs in its own `permissions`. |
| `--concurrency` | top-level `concurrency` with `cancel-in-progress: true` | A new push cancels the run still going for the same group instead of both running to the end. A `concurrency` that is only a group name doesn't cancel anything. |
| `--pr-types=type,...` | every listed type under `types` on the `pull_request` and `pull_request_target` triggers | Without `types`, GitHub runs those triggers only on `opened`, `synchronize` and `reopened`, so a workflow that should react to `ready_for_review` or `labeled` doesn't. |

`--pr-types` takes a comma-separated list, or the flag repeated. A trigger with
no `types` is checked against GitHub's default.

A `cancel-in-progress` set through an expression
(`cancel-in-progress: ${{ github.event_name == 'pull_request' }}`) can't be
resolved, so it gets a [warning](#warnings).

##### Exclusions

- One check: put `# workflow-defaults: allow` on the `permissions:`,
  `concurrency:`, `pull_request:` or `pull_request_target:` line.

  ```yaml
  on:
    pull_request_target: # workflow-defaults: allow
      types: [labeled]
  permissions: # workflow-defaults: allow
    contents: read
    pull-requests: write
  ```

- One file: put `# workflow-defaults: allow` on its `on:` line.

  ```yaml
  on: # workflow-defaults: allow
    pull_request:
  ```

- Whole files by name: add `exclude:` to the hook in your
  `.pre-commit-config.yaml`.

#### `consistent-action-refs`

Fails when the actions of one repository are used at more than one version,
such as `actions/checkout@v4` in one workflow and `actions/checkout@v5` in
another, or `octo-org/shared/setup@v1` beside `octo-org/shared/checks@v2`.
Workflows drift that way when an action is bumped in one file and not the rest,
so two pipelines quietly run different code for the same step.

```yaml
    hooks:
      - id: consistent-action-refs
```

It reads every `uses:` in the repository's workflows (`.github/workflows/`) and
composite actions (`.github/actions/**/action.yml`), on every commit, whatever
the commit changed. A bump in one workflow is then compared with the workflows
the commit doesn't touch, which is how drift usually starts:

- `jobs.<id>.steps[*].uses`
- `jobs.<id>.uses` (reusable workflow calls)
- `runs.steps[*].uses` in an `action.yml`

Uses are compared by `owner/repo`, without regard to case, as GitHub does: one
tag releases every action and reusable workflow in a repository. The version is
everything after `@` (a tag, branch or commit SHA), compared exactly. These are skipped, since they have no version to compare:
local actions and workflows (`./...`), Docker images (`docker://...`), actions in
the same repository (`$/...`), and a `uses:` with no `@`.

A `uses:` set through an expression can't be resolved (GitHub doesn't resolve
one there either), so it gets a [warning](#warnings).

##### Exclusions

- One use: put `# consistent-action-refs: allow` on its `uses:` line. It is
  left out of the comparison entirely, so it neither fails nor makes other
  uses fail. The marker is needed while its version differs from another use
  of the same repository, marked or not.

  ```yaml
  - uses: actions/checkout@v3 # consistent-action-refs: allow
  ```

- A repository that is itself an action keeps its `action.yml` at the root;
  pass it as an argument to compare it too:

  ```yaml
      hooks:
        - id: consistent-action-refs
          args: [action.yml]
  ```

#### `allowed-runners`

Fails when a workflow job runs on a runner label, or in a runner group, that
you haven't allowed. It keeps a repository on the runner images it chose: a
job can't move to a newer image, the other CPU architecture or a larger runner
unless the label is added to the list on purpose. It complements
[`no-latest-runners`](#no-latest-runners), which only rejects floating labels.

`--allow` is required, and takes a comma-separated list of runner labels and
group names. It can be given more than once, and the lists add up.

```yaml
    hooks:
      - id: allowed-runners
        args: ["--allow=ubuntu-26.04-arm,ubuntu-slim"]
```

Alongside [`require-runner-arch`](#require-runner-arch), a label of the other
architecture passes this hook but still fails that one. `ubuntu-slim` is x64
only, so with `--arch=arm64` each job on it also needs
`# require-runner-arch: allow`.

It parses each workflow and reads `jobs.<id>.runs-on` in every form: a label, a
list of labels, or a `group`/`labels` object. Every label must be on the list,
and so must the group name. For a self-hosted runner that means listing
`self-hosted` and each of its other labels.

Jobs that call a reusable workflow (`jobs.<id>.uses`) have no `runs-on`, so
they are skipped; the called workflow's own jobs are checked where it lives.

Labels and group names set through an expression
(`runs-on: ${{ matrix.os }}`) can't be resolved, so they get a
[warning](#warnings).

#### `require-gate-job`

Fails when a pull request workflow's gate job doesn't need every other job. A
gate is the one aggregating check that a branch ruleset requires, so the
ruleset doesn't have to list each job by name. A job left out of the gate's
`needs` never blocks a merge: the ruleset waits only for the gate, and the gate
doesn't wait for that job.

`--job` names the gate and is required:

```yaml
    hooks:
      - id: require-gate-job
        args: [--job=ci]
```

```yaml
jobs:
  lint:
    runs-on: ubuntu-24.04
  test:
    runs-on: ubuntu-24.04
  ci:
    runs-on: ubuntu-24.04
    needs: [lint, test]
    if: ${{ !cancelled() }}
    steps:
      - run: exit 1
        if: ${{ contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled') }}
```

Only workflows triggered by `pull_request` or `pull_request_target` are
checked; `on:` can be an event, a list of events or a mapping. In each one:

- The gate job must exist.
- Its `needs` must list every other job. Jobs that wait for the gate
  themselves, directly or through other jobs, are left out: needing them would
  be a cycle.
- Its `if:` must contain `always()` or `!cancelled()` (spaces ignored). Without
  one, GitHub skips the gate when a job it needs fails, and
  [a skipped job reports success](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-jobs-with-conditions),
  so the pull request can merge.

A `needs` entry that names no job is left to
[actionlint](https://github.com/rhysd/actionlint). A `needs` set through an
expression can't be resolved, so it gets a [warning](#warnings). On the gate,
any job might be in it, so the other jobs aren't checked against it.
#### Workflow lockfile (`gh-actions-lock`)

These hooks wrap GitHub's [`gh-actions-lock`](https://github.com/github/gh-actions-lock)
CLI, the tool behind the `gh actions-lock` extension, rather than parsing
workflows themselves, so the YAML-anchor and [warnings](#warnings) notes above
don't apply to them. They check the workflow lockfile
`.github/workflows/actions.lock`, which pins every action a workflow uses,
including the actions those actions call, to a commit.

Both only read. Regenerate the lockfile yourself after editing a `uses:` line:

```sh
gh actions-lock
```

##### `gh-actions-lock-verify-local`

Fails when an action used in `.github/workflows/` has no entry in the
lockfile. It runs `gh-actions-lock --verify-local`: offline, with no token.

It runs on every commit, whatever changed: it checks the whole repository in
milliseconds, and a file filter would miss a commit that only deletes an
`action.yml` a workflow reaches through `$/` (those in-repo actions are locked
too). It only checks that every action
has an entry, not that the entries are genuine; [`gh-actions-lock-verify`](#gh-actions-lock-verify)
does that.

##### `gh-actions-lock-verify`

Fails when an entry in `.github/workflows/actions.lock` doesn't match GitHub:
a tag that moved, a locked commit no longer in the action's history, a changed
owner, or an unused entry. It runs `gh-actions-lock --verify`, which resolves
every entry as the runner does at job start.

It needs `GH_TOKEN` and the network, so it is in the `manual` stage and never
runs on commit. Run it in CI:

```yaml
      - name: Verify the workflow lockfile
        env:
          GH_TOKEN: ${{ github.token }}
        run: prek run --hook-stage manual gh-actions-lock-verify --all-files
```

Naming the hook id makes that command fail when a repo hasn't configured the
hook, so CI can't skip the check silently. Locally:
`GH_TOKEN=$(gh auth token) prek run --hook-stage manual gh-actions-lock-verify --all-files`.

##### Choosing when they run

The two hooks are separate so each is safe to list with no extra config:
`gh-actions-lock-verify-local` on commit, `gh-actions-lock-verify` only when
asked. Neither runs `gh-actions-lock` without a flag, which rewrites workflows
and the lockfile.

To run either one at another point, override `stages`. For example, to check
provenance before every push, with `GH_TOKEN` set in your shell:

```yaml
    hooks:
      - id: gh-actions-lock-verify-local
      - id: gh-actions-lock-verify
        stages: [pre-push]
```

##### gh-actions-lock version

Both hooks build `gh-actions-lock` from its Go module at the version in `.pre-commit-hooks.yaml`, so neither needs
`gh` or the `gh actions-lock` extension installed. The Go checksum database
rejects a tag that moved after it was first published.

To run a different version, for example to try a new release early, override
`additional_dependencies` on both hooks, so the commit and CI checks agree. The
list replaces the hook's own. Pin the release's commit SHA with its tag in a
comment; Go resolves a tagged commit to that version:

```yaml
    hooks:
      - id: gh-actions-lock-verify-local
        additional_dependencies:
          - github.com/github/gh-actions-lock/cmd/gh-actions-lock@759f9c2d44e8599fa5b29224e5a30c58b3555211 # v0.4.0
      - id: gh-actions-lock-verify
        additional_dependencies:
          - github.com/github/gh-actions-lock/cmd/gh-actions-lock@759f9c2d44e8599fa5b29224e5a30c58b3555211 # v0.4.0
```

Renovate doesn't bump an override, and a repo that keeps one drifts from the
version every other repo runs, so remove it once this repository's pin catches
up.

### mise

#### `mise-settings`

Checks that each mise config (`mise.toml`, `.mise.toml` or `.mise/config.toml`)
follows the repository's conventions, and knows about
[mise monorepos](https://mise.jdx.dev/tasks/monorepo.html). Each check is
opt-in through a flag, and at least one is required.

```yaml
    hooks:
      - id: mise-settings
        args: [--locked, "--tasks=lint,test", "--forbid=Makefile,Taskfile.yml"]
```

A config's directory is its config root: the one it sits in, or the one above
`.mise` for `.mise/config.toml`. Tasks and forbidden files are looked up there.

- `--locked`: `[settings] locked = true` is set, and the lockfile exists beside
  the config: `mise.lock` for `mise.toml`, `.mise.lock` for `.mise.toml`,
  `.mise/config.lock` for `.mise/config.toml`. Each missing part is its own
  finding. A locked config installs only what the lockfile records, so every
  machine and CI run gets the same tool versions.
- `--tasks=name,...`: each task is defined in a root config (see
  [Monorepos](#monorepos)). A task counts when the config has a
  `[tasks.<name>]` table (`[tasks."lint:go"]` for a name with a colon), an
  entry in a `[tasks]` table (`name = "cmd"` or an inline table), or when it is
  an executable file task under the config root, in any of mise's default task
  directories: `mise-tasks/`, `.mise-tasks/`, `mise/tasks/`, `.mise/tasks/` or
  `.config/mise/tasks/`. A task `a:b` is the file `a/b`. Use this to keep the
  task names CI and other tooling call the same across repositories.
- `--project-tasks=name,...`: the same, for each project config in a monorepo.
- `--forbid=file,...`: none of these files exists in the config root, such as a
  `Makefile` or `Taskfile.yml` the repository has replaced with mise tasks.
- `--config-roots`: in a monorepo, `[monorepo] config_roots` lists every
  project, and each plain entry has a mise config (see below).

`--tasks`, `--project-tasks` and `--forbid` take comma-separated lists and can
be repeated. Quote a list inside `args: [...]`, as above: YAML splits an
unquoted value at each comma there.

##### Monorepos

A config whose root config sets `monorepo_root = true` is a monorepo root. Like
mise, the hook takes the nearest one at or above each config, so a nested root
(a tracked sub-monorepo) has its own projects. A config below a monorepo root,
in a directory of its own, is a project; every other config, the monorepo root
included, is a root and is checked as above.

A project is checked differently:

- `--locked` doesn't ask a project for `[settings] locked`, which it inherits
  from the root. It needs its own lockfile unless the root sets
  `[monorepo] lockfile = true`, which keeps one lockfile for every project.
- `--tasks` applies to roots only. Use `--project-tasks` for the tasks every
  project must define.
- `--config-roots` fails a project whose directory no
  `[monorepo] config_roots` entry matches. mise loads only the listed
  directories, so an unlisted project's tasks are silently missing. An entry is
  a path relative to the root or a single-level glob such as `services/*`;
  like mise, the hook ignores entries with `**`, an absolute path or a `..`
  segment. On the root it fails each plain entry whose directory has no mise
  config or task directory.

```yaml
    hooks:
      - id: mise-settings
        args: [--locked, --config-roots, "--tasks=lint,test", "--project-tasks=build,test"]
```

A worktree checked out inside the repository isn't tracked by it, so the hook
never sees its files there; it checks them from inside the worktree instead.

Failure output

```
mise.toml: [settings] locked is not true
mise.toml: lockfile mise.lock is missing
mise.toml: task "lint" is not defined
mise.toml: forbidden file "Taskfile.yml" exists
mise.toml: [monorepo] config_roots entry "services/old" has no mise config
tools/cli/mise.toml: tools/cli is not in [monorepo] config_roots of mise.toml
```

These are about the file as a whole, so the lines give the path only. A config
that isn't valid TOML fails with the parser's error, and so does one whose
monorepo root search reads a config above it that isn't.

##### Exclusions

- One check: leave out its flag, or the task or file name that doesn't apply.
- Whole files: add `exclude:` to the hook in your `.pre-commit-config.yaml`,
  for example for a `mise.toml` in a test fixture.

##### Limits

- The hook runs when a config changes. Deleting the lockfile or a file task,
  adding a forbidden file, or adding a project directory with only file tasks
  doesn't run it, so run it in CI with `--all-files` too.
- It reads one config file. Tasks defined in another config (such as
  `mise.local.toml`), in files listed under `[task_config] includes`, or in
  task directories other than mise's defaults don't count.
- It searches for a monorepo root only up to the top of the path it is given,
  which is the repository root when pre-commit runs it.

### pre-commit config

#### `require-hooks`

Fails when a `.pre-commit-config.yaml` is missing hooks the repository is meant
to run. A config drifts: a hook gets dropped in a merge, or a new repository
starts from an old config. This hook keeps the list of hooks a kind of
repository needs in one place, and checks every config against it.

Say what is required with presets, hook ids, or both. At least one of
`--preset` and `--ids` is required.

```yaml
    hooks:
      - id: require-hooks
        args: ["--preset=base,github-actions,go"]
```

- `--preset=name,...`: the presets' requirements combine, in order.
- `--ids=id,...`: more hooks the config must have, each its own requirement.
- `--skip=id,...`: drops every requirement that names one of these hook ids.

Each flag takes a comma-separated list and can be repeated. Quote a list inside
`args: [...]`, as above: YAML splits an unquoted value at each comma there. A
requirement asked for twice, by two presets or a preset and `--ids`, is checked
once.

A hook counts wherever the config declares it: a remote repo, `local`,
`builtin` or `meta`, at any stage. Only its `id` is compared, so a hook declared
under a `local` repo with the same id as the upstream hook counts. YAML anchors
and aliases are followed.

##### Presets

A preset requirement can list alternatives (shown as `a | b`): any one of them
satisfies it. Most ids are the ones the upstream projects publish, including
their `-docker` and `-system` variants; a few (`gofmt`, `goimports`,
`govulncheck`, `tflint`, `trivy`) are the usual ids of a local hook for a tool
with no upstream one.

A language or tool preset asks for each kind of check that tool has a hook for:
format, lint, validate and scan, each its own requirement. One hook can meet
more than one (`golangci-lint` lints and runs `go vet`; `cfn-lint` validates and
lints). Checkov's upstream `checkov` hook matches only Terraform files, so for
CloudFormation or Dockerfiles give it a `files:` pattern that matches them, or
use `checkov_diff`.

| Preset | Requires |
| --- | --- |
| `base` | `gitleaks` \| `gitleaks-docker` \| `gitleaks-system` \| `trufflehog` \| `detect-secrets`; `detect-private-key`; `check-merge-conflict`; `check-added-large-files`; `check-case-conflict`; `check-illegal-windows-names`; `check-symlinks`; `destroyed-symlinks`; `check-executables-have-shebangs`; `check-shebang-scripts-are-executable`; `check-json`; `check-yaml`; `check-toml`; `check-xml`; `check-vcs-permalinks`; `end-of-file-fixer`; `trailing-whitespace`; `mixed-line-ending`; `fix-byte-order-marker`; `no-commit-to-branch`; `forbid-new-submodules` |
| `github-actions` | `actionlint` \| `actionlint-docker` \| `actionlint-system` \| `arbitre`; `zizmor` \| `arbitre`; `no-latest-runners`; `require-timeouts`; `gh-actions-lock-verify-local` |
| `conventional-commits` | `conventional-pre-commit` \| `commitizen` \| `commitlint` |
| `signed-commits` | `verify-commits` |
| `go` | `gofmt` \| `gofumpt` \| `goimports` \| `go-fmt` \| `golangci-lint-fmt`; `golangci-lint` \| `golangci-lint-full` \| `go-staticcheck-mod`; `go-vet` \| `go-vet-mod` \| `golangci-lint` \| `golangci-lint-full`; `go-mod-tidy` \| `go-mod-tidy-repo`; `govulncheck` |
| `python` | `ruff-check` \| `ruff`; `ruff-format`; `mypy` \| `pyright` \| `basedpyright` \| `ty` \| `pyrefly-check`; `pip-audit` \| `uv-audit` \| `osv-scanner` \| `osv-scanner-docker` |
| `shell` | `shellcheck`; `shfmt` \| `shfmt-src` \| `shfmt-docker` |
| `terraform` | `terraform_fmt`; `terraform_validate`; `terraform_tflint` \| `tflint`; `terraform_checkov` \| `checkov` \| `checkov_container` \| `checkov_diff` \| `checkov_diff_container` \| `terraform_trivy` \| `trivy` |
| `opentofu` | `tofu_fmt`; `tofu_validate`; `tofu_tflint` \| `tflint`; `tofu_checkov` \| `checkov` \| `checkov_container` \| `checkov_diff` \| `checkov_diff_container` \| `tofu_trivy` \| `trivy` |
| `cloudformation` | `cfn-lint` \| `cfn-lint-rc` \| `cfn-python-lint`; `cfn-guard` \| `checkov` \| `checkov_container` \| `checkov_diff` \| `checkov_diff_container` \| `trivy` |
| `containers` | `hadolint` \| `hadolint-docker`; `checkov` \| `checkov_container` \| `checkov_diff` \| `checkov_diff_container` \| `trivy` |

The presets live in [`cmd/require-hooks/presets.yaml`](cmd/require-hooks/presets.yaml),
built into the hook. An unknown preset fails with the list of known ones.

`base` works the same under pre-commit and prek. Its hygiene and syntax hooks
are the ones [pre-commit-hooks](https://github.com/pre-commit/pre-commit-hooks)
publishes, and prek's `repo: builtin` has each of them under the same id. Only
the id is compared, so declare them from that repository (pre-commit has no
`builtin` repo) or, under prek, from `repo: builtin`.

In `python`, the dependency scan can be pip-audit (requirements files or the
installed environment), `uv-audit` from
[uv-pre-commit](https://github.com/astral-sh/uv-pre-commit), which reads
`uv.lock` (`uv audit` is a uv preview feature), or
[osv-scanner](https://github.com/google/osv-scanner), which reads `uv.lock`,
`poetry.lock`, `pdm.lock` and the rest.

In `github-actions`, [arbitre](https://github.com/jdx/arbitre) counts for both
actionlint and zizmor: it is a fork of actionlint that also has zizmor's audits.
It publishes no pre-commit hook, so declare it as a `local` hook with
`id: arbitre`, as its docs show.

A few `base` hooks need care:

- `no-commit-to-branch` fails on a checkout of `main` or `master` (pass
  `--branch` to change which). Pull requests check out a detached merge commit,
  which it allows, but a CI job that runs on the branch itself, such as on a
  push to `main`, needs `SKIP=no-commit-to-branch`.
- `forbid-new-submodules` suits most repositories. One that uses submodules on
  purpose can drop it with `--skip=forbid-new-submodules`.

There is no Pulumi or CDK preset. Neither tool publishes a pre-commit hook, and
their real checks run while the program runs (`pulumi preview`, `cdk synth`),
which a preset of hook ids can't require. Use the preset for the language the
program is written in (`go`, `python`, ...), and run the rest in CI:

- Pulumi: policy packs with `pulumi preview --policy-pack <dir>`, which works
  with any backend, including a self-managed one, and unit tests with mocks.
- CDK: [cdk-nag](https://github.com/cdklabs/cdk-nag), or a synth-time policy
  validation plugin such as
  [`@cdklabs/cdk-validator-cfnguard`](https://github.com/cdklabs/cdk-validator-cfnguard),
  checked by running `cdk synth` in CI. For TypeScript,
  [`eslint-plugin-awscdk`](https://github.com/ren-yamanashi/awscdk-lint) lints
  the CDK code itself and runs in your `eslint` hook.

Failure output

```
.pre-commit-config.yaml: missing one of "gitleaks", "gitleaks-docker", "gitleaks-system", "trufflehog", "detect-secrets" (preset base)
.pre-commit-config.yaml: missing hook "govulncheck" (preset go)
.pre-commit-config.yaml: missing hook "check-yaml" (--ids)
```

A missing hook has no line in the file, so these lines give the path only.

##### Exclusions

- One requirement: pass its hook id, or any of its alternatives, to `--skip`.

  ```yaml
        args: ["--preset=base,go", --skip=govulncheck]
  ```

- Whole files: add `exclude:` to the hook in your `.pre-commit-config.yaml`,
  for example to leave a nested config in a vendored directory alone.

##### Limits

- The hook runs when `.pre-commit-config.yaml` changes. A new release of this
  repository can add to a preset, so run it in CI with `--all-files` too.
- It checks that a hook is declared, not that it runs: a hook in the `manual`
  stage, or one that a `files` pattern never matches, still counts.

#### `require-frozen-hooks`

Fails when a remote repo in `.pre-commit-config.yaml` isn't frozen. A tag can be
moved to different code, which then runs on every machine that installs the hook;
a commit SHA can't. The `rev` must be a full commit SHA, with the tag it came
from in a comment:

```yaml
  - repo: https://github.com/gitleaks/gitleaks
    rev: 83d9cd684c87d95d656c1458ef04895a7f1cbd8e # frozen: v8.30.1
```

`prek autoupdate --freeze` and `pre-commit autoupdate --freeze` write both, and
Renovate's pre-commit manager reads the comment to bump them together.

```yaml
    hooks:
      - id: require-frozen-hooks
```

`local`, `meta` and `builtin` repos have no `rev`, so they are skipped. YAML
anchors and aliases are followed; an aliased `rev` can have its comment on the
alias or on the anchor.

Failure output

```
.pre-commit-config.yaml:12: https://github.com/gitleaks/gitleaks rev "v8.30.1" is not a full commit SHA
.pre-commit-config.yaml:20: https://github.com/scop/pre-commit-shfmt rev has no "# frozen: <tag>" comment
```

##### Exclusions

- One repo: put `# require-frozen-hooks: allow` on its `rev` line.

  ```yaml
    rev: main # require-frozen-hooks: allow
  ```

- Whole files: add `exclude:` to the hook in your `.pre-commit-config.yaml`.

##### Limits

- It works offline, so it doesn't check that the SHA is the tag's commit.
  `prek update --check` does, over the network, but it also fails when an update
  is available.
- It doesn't check `additional_dependencies`, or prek's `prek.toml`.

### Git

These hooks check commits.

#### `verify-commits`

Fails a push that sends an unsigned commit, or one with a bad signature. It runs
at `pre-push`, so you can still commit unsigned (a WIP commit, or
`git -c commit.gpgsign=false commit`) and sign before you push.

```yaml
default_install_hook_types: [pre-commit, pre-push]
repos:
  - repo: https://github.com/zendern/pre-commit-hooks
    rev: <full commit sha>  # frozen: vX.Y.Z, a release with this hook
    hooks:
      - id: verify-commits
```

After adding it, run `prek install` (or `pre-commit install`) again so git runs
the `pre-push` hook.

The hook checks each commit the push sends that no remote-tracking ref has yet,
so commits already on a remote are skipped. GPG and SSH signatures both count.
By default the hook doesn't check who signed: a signature git can't check
locally, such as an SSH signature with no `gpg.ssh.allowedSignersFile`, passes.
A signature git checks and finds bad (`%G?` is `B`) fails.

Failure output

```
Push blocked: these commits are not signed with a signature this hook accepts:
  adbfecc90a2e feat: b (no signature)
Sign them on the branch being pushed: git rebase --rebase-merges --exec 'git commit --amend --no-edit -S' 4f5fb4b2c1e0
```

The last line is a command you can run as is. It re-signs every commit from the
oldest failing one to `HEAD`, starting at that commit's parent (or `--root`),
and keeps merge commits.

##### Strict mode

With `--strict`, a commit passes only when git reports its signature as good
(`%G?` is `G`). Signatures git can't check fail, as do GPG keys that are in the
keyring but not trusted (`U`), expired signatures or keys, and revoked keys.

```yaml
    hooks:
      - id: verify-commits
        args: [--strict]
```

Every developer then needs the signers' keys trusted locally. For SSH, list them
in `gpg.ssh.allowedSignersFile`. For GPG, set ownertrust on each key, or put
`trust-model always` in `gpg.conf` to trust every key in the keyring.

##### Limits

- `git push --no-verify` skips the hook, and nothing checks on the server. A
  GitHub ruleset that requires signed commits covers that.
- pre-commit gives the hook only the first ref of a push with several refs, so
  only that ref's commits are checked.
- Commits made before you started signing fail the first push that includes
  them. Re-sign them with the command in the failure output.

## Development

Install [mise](https://mise.jdx.dev/getting-started.html), then activate it in
your shell (`mise activate`), or run tasks with `mise run`. Then:

```sh
mise run setup   # alias: mise run install-tools
```

`mise run setup` runs `mise install`, which installs every tool pinned in
`mise.toml` (Go, [prek](https://prek.j178.dev), golangci-lint, govulncheck,
go-licenses, go-test-coverage, gotestsum, gremlins, svu) into mise's own
store, then `prek install` for the git hooks. Run it in the main checkout, not
a worktree: the git hooks are shared by worktrees and run the prek of
whichever checkout installed them. Go is the version in `mise.toml`, which must
match the `go` directive in `go.mod`.

Every check lives in `.pre-commit-config.yaml` and runs on commit: file
hygiene, zizmor, golangci-lint (with gofumpt and goimports), this repo's own
hooks on its workflows (including the lockfile check), the manifest check,
`go mod tidy`, govulncheck, and go-licenses. Commit messages are checked
against Conventional Commits. Tests with a 95% coverage gate
(`.testcoverage.yml`) run on push instead (`mise run all-tests`, a `pre-push`
hook), and CI runs them in its own `go-test` job, in parallel with the other
hooks. Pushes run
[`verify-commits`](#verify-commits) from the checkout, so an unsigned commit
can't be pushed. CI runs the commit hooks on every file. A push to `main` skips
that run when the merge is exactly a PR head whose `workflow-summary` check
passed (`tree-check`), unless the merge changed a cache input (`go.mod`,
`go.sum`, `mise.toml`, the prek config) or `main` has no tools cache. The
release job still runs, since it waits on `workflow-summary`, not on the
checks. Mutation testing (gremlins, 95% efficacy and mutant coverage in
`.gremlins.yaml`) is too slow for a hook: the `mutation` workflow runs it on
the packages a PR changes, and on the whole module weekly. A tagless
`switch { case cond: }` fails lint (`tools/lint/rules.go`), because gremlins
cannot mutate case conditions; write `if` statements.

Workflows reference actions by tag, and `.github/workflows/actions.lock` pins
every one of them, including the actions they call, to a commit. After adding
or changing a `uses:` line, run `mise run lock` (`gh actions-lock`, which needs the
[extension](https://github.com/github/gh-actions-lock) and a `gh` login). The
[`gh-actions-lock-verify-local`](#gh-actions-lock-verify-local) hook fails a
commit whose lockfile is incomplete, and CI runs
[`gh-actions-lock-verify`](#gh-actions-lock-verify) against GitHub. Renovate
relocks when it updates an action.

```sh
mise run check                    # every hook on every file (CI's checks job)
mise run test                     # tests with the race detector, each test listed
mise run cover                    # tests with the coverage gate, each test listed
mise run all-tests                # every test suite (the pre-push hook and CI's go-test job)
mise run lint                     # golangci-lint
mise run fmt                      # gofumpt and goimports
mise run mutate                   # mutation testing
BASE=<ref> mise run mutate-diff   # mutation testing of packages changed since <ref>
mise run vuln                     # govulncheck
mise run licenses                 # dependency license check
mise run lock                     # regenerate .github/workflows/actions.lock after editing a uses: line
mise run next-version             # the version merging this branch would release (nothing if none; CI's release job uses it)
```

### Releases

Merging to `main` releases automatically. CI's `release` job runs
[svu](https://github.com/caarlos0/svu) over the
[Conventional Commits](https://www.conventionalcommits.org/) since the last
tag: a `fix` cuts a patch, a `feat` a minor, and a breaking change (`feat!:`,
or a `BREAKING CHANGE:` footer) a major. Any other change to the code a
consuming repo runs (`cmd/`, `internal/`, `go.mod`, `go.sum`,
`.pre-commit-hooks.yaml`, tests and test fixtures aside), such as a `refactor`
or `perf`, cuts a patch too. Anything else (`docs`, `ci`, `chore`, tests)
releases nothing. The release notes are generated from the merged PR titles, so
give a squash-merged PR a conventional title.
