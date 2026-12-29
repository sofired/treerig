# Contributing

Thanks for looking. A few things that make contributions land smoothly.

## Before you open a pull request

See "Go" below for the checks to run before opening a pull request. CI runs
on Linux and macOS; "CI" below says how much of it runs when.

Report security vulnerabilities privately through GitHub (see
[`SECURITY.md`](SECURITY.md)), not as an issue or pull request.

Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).
Report conduct problems to conduct@sofired.io.

## Pull request size

Keep each pull request small enough to review in one sitting: **under 1,500
changed lines and under 100 files**, counting tests, golden files and docs. The
two numbers are where review stops working here. The review bot does not
approve a pull request past 1,500 changed lines, and on a large diff it reads
only part of it; CodeRabbit skips a pull request past 100 files. Past either
limit, a maintainer is left to review the whole change alone, which is not a
meaningful review either.

Size is decided before the code is written, not after:

- **Split the issue first.** When an issue will not fit in one pull request,
  break it into steps that each will, as sub-issues or a task list on the
  issue, and agree the split before starting.
- **Split along seams that review well.**
  - A pure rename or sweep goes in a pull request of its own, with no other
    change in it.
  - Plumbing (a new interface or option) can land before the behaviour that
    uses it.
  - One command or one behaviour goes in each pull request.
  - A change's tests, golden files and docs go with it, never in a later batch.
  - Golden files count against the file limit and move in groups. The help
    text of a global flag (`--progress`, `--verbose`, `--config`) is in about
    100 of them, so a change to it goes in a pull request of its own; a
    command's golden cases are renamed with the pull request that moves the
    command, unless that would reach 100 files: then the renames go in pull
    requests of their own that only rename, each under the limit.
- **Stack only when a step needs the one before it**, and keep each pull
  request reviewable on its own. Merge from the bottom up.
- **Stop when one grows.** A pull request heading past either limit is split
  before it is finished, not after it is opened.

When a change cannot be split (a mechanical sweep that has to land at once),
say so in the description, say how it was made, and say what was checked. It
gets the review bot's partial review (CodeRabbit skips it past 100 files) and a
maintainer's, nothing more.

## Issues

An issue says enough to implement it without asking:

- a short description, and a link to the design section it builds, if any;
- a task list;
- **Docs and goldens:** the pages under `docs/` and the golden files it will
  change;
- **Size:** an estimate, and, when it will not fit in one pull request, its
  pull-request steps, each with its scope (see "Pull request size");
- **Done when:** outcomes a test or a reader can check.

Name code by its symbol or its message, never by a line number, which goes
stale with the next change.

## User-visible changes

A pull request that changes what a user or a script sees (a command, a flag,
an output line, an exit code, a JSON key, a `doctor` check ID, stored state)
adds its line to `docs/upgrading-to-1.0.md` and to the "Unreleased" section of
`CHANGELOG.md` in the same pull request, or says "No user-visible change" in its
description. The notes are written as the work lands, not at the end.

- A command's one-line help is written in its final form by the pull request
  that changes the command: the line the design's first screen or `help --all`
  screen gives it, or, for a subcommand neither screen lists, a line in the
  same style.
- A pull request that adds, moves, renames or removes a command, or changes a
  flag, a stream or an exit code, also changes that command's section in
  `docs/reference.md`. The `TestReference` tests
  (`internal/cli/reference_test.go`) check that every command has a section,
  at the heading level its depth gives, and that every section names a command;
  review checks the flags, streams and exit codes, until #278's docs test does.
- A removed name stays only in design notes, release notes, the changelog and
  the two upgrading pages (`docs/upgrading-to-1.0.md` and
  `docs/upgrading-from-a-pre-rename-build.md`); in what still talks to a 0.1.x
  release, which knows only the old names (the teardown gate's fallback for a
  0.1.x pin, release-smoke's legs for older tags); and, until #219 removes them,
  the stubs, their own tests and the docs that describe them.
  `TestRemovedNames` in `internal/style/removednames_test.go` checks this for a
  command typed after `treerig` or `trig`, or after the `%s` that stands for the
  program's name in a Go format string. A pull request
  that removes a command adds it to `removedNames`, rewrites each place that
  tells a reader to run it, and lists each place that must keep it in
  `removedNameAllowed`, with its reason; a removal split across pull requests
  lists there the places it has not swept yet, with the pull request that
  will. An entry that names nothing fails the test.

## What we care about

**Ownership is a safety property, not a feature.** Anything that removes a
resource must prove the resource belongs to the worktree first. A change that
makes teardown "work" by matching on a name will not be merged.

**Locks do not lie.** Never add a code path that clears a lock based on age
alone. Recovery is explicit and goes through `lock.Clear`.

**Library code takes values; the entry point reads the environment.** Only
`cmd/treerig`'s `main` reads `os.Args` or `os.Environ` directly. Everything
else receives the name, the working directory and environment values as
parameters. `cli.MainProcess` is the second entry point: it too is handed
them by `main`, and it sets the process-wide runner and command order once, so
it is never called concurrently or from a test. The runner seam is
`run.Runner` (`internal/run`), with `internal/run/fakerun` standing in for
tests. `internal/style`'s `TestOnlyTheEntryPointReadsTheEnvironment` enforces
this for the environment readers it lists; an allow-list entry there needs a
reason a parameter cannot meet.

**Storage identity is a contract.** `internal/brand` names things that end up
on disk or in Docker — see its own tests. Changing any of them is a
migration for every existing user and needs a versioned record schema or a
migration command — not a find-and-replace. Every store treerig reads back
carries a format version (`internal/stateformat`, pinned by its tests), and a
build refuses a newer one; `docs/design/state.md` lists the stores, the
refusal, and how a migration is added.

**One set of words.** Users see *worktree* (the whole thing), *directory* (its
files on disk) and *environment* (what treerig adds: containers, networks,
volumes, data and the URL); [docs/design/cli-1.0.md](docs/design/cli-1.0.md#words)
sets them. *Checkout* goes from the repository by 1.0 (owner decision, 2026-10-22):
new code, tests, docs and design notes don't use it, and a change removes it
from what it rewrites. `TestRetiredWord` (`internal/style/retiredword_test.go`)
fails on it in a tracked file's content or path, in any letter case: write
*worktree*, *directory* or *environment* instead. Git's own words stay and pass
(`git checkout`, `actions/checkout`, sparse-checkout), and so does the word
quoted or in italics in the files that state this rule. `retiredWordUnswept`
names the files #218 has not swept yet; it is not for new files, and a file
that no longer has the word must leave it. `docs/design/` is allowed whole, so
the test cannot hold design notes to this rule; review does.

The pre-release rename (owner decision, 2026-10-15) changed every storage name
without a migration because nothing had shipped. From the first pre-release
(v0.1.0-rc.2), the migration rule above applies in full.

## Repository layout

The build lives in `cmd/treerig` and `internal/`, one package per concern:

```
cmd/treerig/               entry point: argv and the environment come in here and
                          are handed down as parameters; library code never looks
                          a variable up by name itself
internal/
  cli/                    command tree, dispatch, error reporting
  commands/               the everyday verbs as plain functions over a context
  config/                 treerig.toml schema, discovery and the JSON Schema it publishes
  shape/                  the small schema library config files are validated
                          against, strict about unknown keys
  hooks/                  hook protocol and sequencer
  progress/               the Progress interface and its plain writer: a line per phase, a heartbeat
  ports/                  the lock-free loopback port allocator and its free-port probe
  overview/               per-worktree cards, the snapshot, and the rendered overview page
  router/                 the shared router's Compose stack per network mode, mode
                          detection, its file-provider route files and their
                          repair, and the ports it keeps
  shared/                 a repository's shared services: run once per repository in a
                          Compose project of their own, connected to each worktree
                          that uses them
  backend/                the Compose backend: labels, overrides, inventory, reap
  worktree/               what the control plane and backend both say about a worktree,
                          and `Classify`, the one place that turns plain inputs into
                          the state words
  worktreestate/          gathers those inputs (registrations and their history, Git's
                          worktree list, one `docker ps -a` per label namespace, the
                          mount table) for `status`, `list`, the overview
                          and `doctor`
  registry/               identity markers, slugs, the registry
  lock/                   flock-based locks and their checked recovery
  binstore/               the content-addressed store `remove
                          --dev-teardown` runs itself from, outside any checkout
  teardown/               the store behind the pinned teardown binary: the pin file,
                          its installed binaries, the sweep of stale ones, and the
                          verified descriptor `remove` executes
  releasefetch/           the bounded HTTPS fetch of a release for `teardown pin`:
                          URLs, checksums.txt, the cosign policy, archive extraction
  semver/                 a small, strict Semantic Versioning 2.0.0 comparer
  settings/               the machine's own settings.toml, read as strictly as treerig.toml
  layout/                 where everything lives under the treerig root and control home
  files/                  owner-only, symlink-refusing filesystem primitives
  text/                   the filter every printed line goes through
  brand/                  the product name and the presentation/storage split
  stateformat/            the format version of each stored state, and the
                          refusal of one a newer treerig wrote
  clierr/                 the error type a command reports and exits with
  logger/                 the stdout/stderr split every command writes through
  run/, run/osrun,
  run/fakerun/            the subprocess seam, and its real and fake implementations
  docker/                 runs the `docker` CLI and tells it apart from Docker being unavailable
  procid/                 process identity and process-table lookups, for lock recovery
  lifecycle/              signal handling and the lock-ordered mutation wrapper
  style/                  the code-style rules gofmt, vet and staticcheck don't
                          enforce, written as tests over the module's own source
```

## Tests

Unit tests are hermetic: no Docker, no real Git, no network. They mock at
the `run.Runner` seam (`internal/run/fakerun`), and live beside the code
they test, in the same package's own `_test.go` files.

`//go:build integration` marks a test that touches something real: a
process, a signal, or a Docker daemon — including the streams contract,
which spawns the built CLI as a process, since which stream a line lands on
is only a contract if it survives the entry point, and no mock at the
`run.Runner` seam can prove it. These are excluded from the default
`go test ./...` and run separately (see "Go" below).

`remove` on a development build (a plain `go build`, which reports
`0.0.0-dev`) refuses without a pinned teardown binary, while a release build
(`semver.IsPublishedRelease`) removes with itself (`docs/design/teardown.md`,
#146). So every suite that runs it through a built binary pins that binary first,
in its own scratch root, with `pinWithEnv`
(`internal/cli/teardown_gate_integration_test.go`), unless it is the test of the
release path, which builds with `-X …/brand.Version=0.1.0-rc.3` (`buildVersioned`)
and pins nothing. The gate is skipped by
`cli.Main` and by an `Env` built by hand (its `Executable` and `Exec` are nil), so
in-process tests need nothing. The frozen `remove` goldens under
`internal/cli/testdata/output` (their directory names begin `worktree remove`)
carry the gate's two lines, with the stored
binary's name scrubbed to `DIGEST`. `--dev-teardown` is a flag and nothing
else: `internal/style` fails if a setting, a `treerig.toml` key or an
environment variable names it.

What each version wrote is kept under `internal/cli/testdata/v<version>/`
(`v0.1.0` today; its README names the tag, the archive's SHA-256 and the script,
`internal/cli/testdata/regenerate-corpus.sh`, which runs that version's binary
against the shell fake Docker in `internal/cli/testdata/fakedocker`).
`TestV010StateCorpus` copies each directory into a scratch root and runs `status`,
`list`, `doctor`, `down` and `remove` over it on every pull request, with
no Docker, so a change to a stored format or its reader fails at once. It is in the
`go` job, which runs the integration build on Linux and macOS, with and without
cgo. A migration adds the next version's directory with the script's `--binary
PATH --version <next>` from its own build and keeps the older ones; after the
release is tagged, whoever cut it regenerates that directory from the release
binary by hand (`docs/design/state.md`, "Adding a migration"). Never edit the corpus by hand: regenerate it.

`TestRealV010PinRemovesARealWorktree` (`internal/cli`) removes a real worktree
through the real v0.1.0 binary. It brings up a linked worktree with the build
under test against a real Docker daemon, pins v0.1.0, runs `remove`, and asks
the daemon, by label, for any container, volume or network the worktree owned.
It starts the shared router, which is one Compose project per Docker daemon, so
it is not meant to run locally: it runs only under GitHub Actions, in the
`docker-old-pin` job of `go.yml`. That job sets `TREERIG_TEST_V010_REQUIRED=1`,
`TREERIG_TEST_V010_BINARY` (the binary `release-smoke.sh fetch-old`
checked) and `TREERIG_TEST_V010_ROOT` (the scratch root its last step
sweeps). Under Actions without `TREERIG_TEST_V010_REQUIRED=1` the test skips,
so the `docker` shards pass it by; with it, a missing binary or Docker daemon
fails it. Outside Actions it always skips. Its resource assertion,
`requireNoOwnedResources`, takes the inventory as a parameter and has a unit
test that needs no Docker.

Every module with security-relevant behaviour — path containment, file
modes, lock recovery, identity markers — has a dedicated test file. Keep it
that way.

A Docker suite (a `*_docker_integration_test.go` file) skips itself when no
daemon answers `docker info`, unless `TREERIG_TEST_REQUIRE_DOCKER=1` turns
that into a failure instead. `TREERIG_TEST_SKIP_DOCKER=1` skips it even when a
daemon answers. CI's `go` jobs set the second and its `docker` job the first,
so the Docker suites run once, in parallel with everything else. The Docker
suites sweep anything a killed run left behind, without regard to age, so
run one of them at a time on a machine.

CI splits the `docker` job into ten jobs, the `-race` and no-cgo legs times
five shards, each on its own runner and daemon: `internal/commands` in three,
`internal/router` and `internal/cli` in a fourth, and every other package in
the fifth. A shard is selected by
`.github/scripts/commands-shards.sh run <1|2|3|slow|rest>`. It names the slow
`internal/commands` tests for shards 1 and 2 and sends every other test, new
ones included, to shard 3; it names the two packages for `slow` and computes
`rest` with `go list`, so a new package needs nothing. Its `check`, run on
the three commands shards, fails them unless every top-level test in
`internal/commands` is in exactly one shard and every package is in exactly
one, so a renamed test or package, or an overlapping name, cannot drop one or
run it twice. When a slow Docker test
makes a shard the longest, move its name into the shorter of the first two
lists.

A job of its own, `docker-compose-2-24`, runs the real-daemon tests with the
Compose 2.24.6 release binary on every code change: `internal/backend` and
every test named `…OnARealDaemon`, without `-race`. It fails unless
`docker compose version --short` starts `2.24.6`, and on any skip that means
Docker or Compose is missing. `go.yml` has the details: the pinned checksum
(bump `COMPOSE_VERSION` and `COMPOSE_SHA256` together) and the allowed skips.
`docs/platforms.md` says what CI covers; no Engine version is required.

Another, `git-2-36`, runs the tests that use a real Git on Git 2.36, the oldest
treerig supports, on every code change: `internal/registry`,
`internal/worktreestate`, `internal/commands` and `internal/cli`, with the
integration build, without cgo and with `TREERIG_TEST_SKIP_DOCKER=1`. They run
in a container from the `alpine/git` 2.36.3 image, pinned by digest, with the
runner's Go mounted in, and the job fails unless `git --version` there says
2.36. A package whose tests run a real Git joins the job's list. Updating the
image is an edit to `GIT_IMAGE`, tag and digest together. A test that needs a
newer Git fails the job: raise the floor first, or do without. Raising it
moves `gitMinimum`, the docs that state it, and the job: `GIT_IMAGE`, the
version its test step checks for, and its name and id, which `ci` and this
section name.

## CI

`go.yml` runs on pull requests, on the merge queue, on pushes to `main` and
nightly, and runs less where a full run would repeat itself:

- **A pull request** runs Linux in full (format, vet, staticcheck, the build,
  the tests with `-race` and without cgo, the Git 2.36 leg, the Docker shards,
  the Compose 2.24.6 leg, `docker-old-pin` and the release snapshot) and, on
  macOS, the tests without cgo, the build that ships. A new
  push cancels the pull request's run in progress.
- **The merge queue** runs everything for a code change, the macOS `-race`
  run included, on the pull request merged with `main`, before it merges (a
  Markdown-only change runs the `docs` job, as below). A pull request in the
  queue need not be brought up to date with `main` first: the queue tests
  the combination, so merge `main` in only to resolve a conflict.
- **A push to `main`** runs as a pull request does, since the queue already
  ran that commit in full.
- **The nightly run** (03:17 UTC) runs everything on `main`, as a net for what
  a trimmed run missed. GitHub emails a failure to whoever last changed the
  schedule, and stops a schedule after 60 days without activity in the
  repository.
- **A pull request or merge group that changes Markdown only**, outside
  `internal/` and `.github/`, runs just the `docs` job (a push to `main` and
  the nightly run always run in full): the tests that read Markdown (`internal/style`, the TOML
  examples in `internal/config`, doctor's documented check IDs in
  `internal/commands`, and the command reference's headings in `internal/cli`). `.github/scripts/ci-changes.sh` decides, and a new test
  that reads a Markdown file joins the `docs` job's list.

Format, vet, staticcheck and the build check run on Linux only, vet and
staticcheck a second time with `GOOS=darwin`; the macOS minutes go to the
tests. The ruleset on `main` requires one check, `ci`. It passes only when
every job the change calls for succeeded: `go`, `git-2-36`, `docker`,
`docker-compose-2-24`, `docker-old-pin` and `release snapshot` for a code change,
`docs` for a Markdown-only one. The other set is
skipped.

## Go

**Toolchain:** the Go version in [`go.mod`](go.mod).

The brand SVGs in `docs/brand/` come from `docs/brand/source/build.py`, which
needs Python 3 and its standard library only. Go remains the project language.

**Before you open a pull request:**

```bash
gofmt -l cmd internal                                             # must print nothing
go vet ./...
go vet -tags integration ./...
go run honnef.co/go/tools/cmd/staticcheck@2025.1.1 ./...
go run honnef.co/go/tools/cmd/staticcheck@2025.1.1 -tags integration ./...
go test -race ./...                                               # unit
go test -race -p 1 -timeout 20m -count=1 -tags integration ./...  # real git, processes, signals, Docker, goldens
CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go test -p 1 -timeout 20m -count=1 -tags integration ./...
```

The `CGO_ENABLED=0` run matters on its own: cgo changes how the Go runtime
behaves (an extra thread, notably), and releases build with it disabled.
The integration runs use `-p 1`, one package at a time: the Docker suites pick
the router's index and ping ports from a deterministic hash start, so packages
running in parallel collide on them. `-timeout 20m` replaces Go's 10-minute
per-package default: `internal/commands` takes about 5 to 7 minutes under
`-race` on CI and about 12 on a slower machine, and keeps growing, so the
default is too tight. A timeout panic skips `t.Cleanup`, which can leave Docker
resources behind: only some suites, such as the router's, sweep what an earlier
run abandoned. `-count=1` stops Go from replaying a cached pass, which would
never reach the Docker daemon.

The `-race` integration run above also runs the streams contract
(`internal/cli/streams_integration_test.go`'s `TestStreamsContract`), against
a binary it builds itself.

`internal/cli/testdata/golden/`, `output/` and `teardown/` are plain,
hand-maintained fixture corpora, one directory per case: update a fixture by
hand, or run `go test ./internal/cli/... -run 'TestGolden|TestTeardown' -update`
after a change to the command tree, help wording or an error message.
`-update` covers `golden/` and `teardown/`; `output/` is edited by hand.
`-update` only writes what `cli.Main` produced over the fixture; it never
judges whether that output is correct, so review every diff it leaves before
committing it, the same way any other testdata file in this repository is
updated. See golden_test.go's and output_integration_test.go's own package
comments.

`-update` never prunes either. A pull request that renames or deletes a case
moves or deletes its directory in the same change: `git mv` or `git rm` the
directory, then run the check. `TestFixtureDirectoriesMatchCases` (`golden/`
and `teardown/`, in a plain `go test ./internal/cli/`) and
`TestOutputFixtureDirectoriesMatchCases` (`output/`, only with `-tags
integration`) fail on any entry of the tree, a stray file included, that no
case names, and on a case with no directory. Other entries of
`internal/cli/testdata` are not checked.

`schema/treerig.schema.json` is generated, not written: `treerig config schema`
prints it from the same `internal/shape` definitions that validate
`treerig.toml`. After changing the config schema or a field's description,
regenerate it with `go run ./cmd/treerig config schema > schema/treerig.schema.json`;
`TestSchemaFileIsCurrent` fails until you do. Every field needs a
`Describe(...)`, which editors show on hover. Examples in `treerig.example.toml`,
the README and `docs/` stay TOML 1.0 (no multi-line inline tables); a test checks them.
`treerig init` writes the starter in `internal/config/starter.go`: a short
template, not a copy of the example, with its commented-out service and hooks
checked against the schema by `TestStarter`. Rename or remove a key there when
you rename or remove it in the schema.

**Go style,** beyond gofmt, go vet, and staticcheck:
- No naked returns — a function with named results still returns them
  explicitly.
- A temp directory that meets a path comparison is physical: use
  `registrytest.TempDir`, not `t.TempDir()` directly, since macOS's temp
  directory is a symlink into `/private`.
- A test that runs `up` never takes a port from the default loopback range
  (20000-29999), which a developer's own worktrees use. A unit test gets
  `registrytest.PortRange` and a probe that binds nothing from
  `commandstest.World`; a scratch treerig root under a real binary or daemon
  writes its `settings.toml` with `registrytest.WriteScratchSettings`. Where
  the treerig root and the control home are one directory, claim it first with
  `registrytest.ClaimControlHome`, since treerig adopts only a directory it
  created.
- A helper process that must stay alive parks with a `for { time.Sleep(...) }`
  loop, never `select {}` — with nothing else runnable, Go's deadlock
  detector exits a process blocked in `select {}` unless cgo is linked, which
  hides the bug on a cgo build and reproduces it on macOS or
  `CGO_ENABLED=0`.
- No spike markers, and every TODO names an issue: `TODO(#issue)`. Both are
  enforced by `internal/style`.
- Every new function and method gets a doc comment, test helpers in
  `_test.go` files included: what it does and why, not a restatement of its
  signature. `Test*` functions are exempt, since their `t.Run` titles describe
  them. CodeRabbit checks this on each pull request, against an 80%
  threshold.

## Releases

A release is a `v*` tag. The Release workflow
(`.github/workflows/release.yml`) tests the tag and checks that its commit is
on `main`, then GoReleaser (`.goreleaser.yaml`) builds linux/darwin on amd64
and arm64 with `CGO_ENABLED=0` and `brand.Version` set from the tag, and
publishes a GitHub Release with the archives, the source archive, the `.deb`,
`.rpm` and `.apk` packages, `checksums.txt`, its cosign (keyless) bundle and
release notes from the commits since the previous tag. The job then attests the
build provenance of every file. A final job opens a pull request in
`sofired/homebrew-tap` and drives the tap's own bottle and publish workflows to
land it. The names, the signing identity and what depends on them are in
[`docs/design/release.md`](docs/design/release.md); renaming `release.yml` or a
file-name template is a migration.

**One-time setup** (done before the first pre-release, `v0.1.0-rc.2`; each item is a
blocker, not a nicety). Keep this list as the checklist for recreating the
repository, the `release` environment or the tap, and for finding why a release
job fails at one of these steps:

- [ ] The repository is public. Every channel downloads release assets
  anonymously, and build provenance attestations need it on this plan.
- [ ] A `release` environment (Settings, Environments) with required
  reviewers, and a deployment rule limiting it to the tag pattern `v*`. Both the
  `release` and `homebrew-tap` jobs run in it. It protects the tap token and
  adds a human approval; it is not what controls the signing identity (the tag
  ruleset below and the on-`main` check are).
- [ ] A tag ruleset for `v*` (Settings, Rules): only maintainers may create
  them, and nobody may update or delete one. The workflow also refuses a tag
  whose commit is not on `main`.
- [ ] `HOMEBREW_TAP_TOKEN`, a secret in the `release` environment: a
  fine-grained personal access token for `sofired/homebrew-tap` only, with
  Contents, Pull requests and Actions read and write, and an expiry. Put the
  expiry in a calendar; when it lapses the tap job fails on its checkout. Without
  the secret the tap job notes that it skipped and the release itself is
  unaffected.
- [ ] If you protect the tap's `main`, let GitHub Actions push to it or bypass
  the rule: the tap's `publish.yml` (`brew pr-pull`) pushes the bump and its
  bottle block straight to `main` with the workflow's `GITHUB_TOKEN`, after the
  pull request this job opens has passed the tap's checks.
- [ ] The first tap pull request starts from `packaging/homebrew/treerig.rb`;
  later ones only change its `url` and `sha256`. Change the formula's body in
  the tap, and keep the template in step.

**Cutting a release:**

1. `main` is green and holds what you mean to ship.
2. Tag the commit and push the tag: `git tag vMAJOR.MINOR.PATCH && git push
   origin vMAJOR.MINOR.PATCH`. The tag is the version (`v1.2.3` reports
   `1.2.3`); it must be a strict semantic version that treerig reads as a release
   (no leading zeros, no `+build`, not `0.0.0`, no `git describe` tail), which
   `.github/scripts/validate-tag.sh` checks and `internal/semver`'s tests hold to
   `IsPublishedRelease`. A tag with a pre-release suffix
   (`v1.2.3-rc.1`) publishes a GitHub pre-release, which is never "latest", and
   does not touch Homebrew. Release notes list the commits since the previous
   tag, so after an rc they cover only what changed since the rc. For the first
   stable release after release candidates, write the notes by hand to cover the
   whole release and paste them on the release page once the run publishes it.
3. Approve the run in the `release` environment, and watch it. Approval is
   requested once per gated job, so twice per release: first `release`, then
   `homebrew-tap`. When it finishes, check the release page, then try `brew install sofired/tap/treerig`,
   `install.sh` and one package.
4. Look at the **Release smoke** run that follows (Actions, "Release smoke"; see
   below). It is not part of the release and does not hold it up.

   The smoke workflow, and the script it runs, come from `main` (a
   `workflow_run` workflow runs from the default branch), not from the tag. So
   merge any change to `release-smoke.yml` or `.github/scripts/release-smoke.sh`
   before you tag, or dispatch it afterwards with "Use workflow from: main".

**Release smoke** (`.github/workflows/release-smoke.yml`, #147) checks the
published release the way a user meets it. It has two kinds of job: "Read and
validate the tag", and a `smoke` job on each of `ubuntu-latest`,
`ubuntu-24.04-arm` and `macos-latest` (linux/amd64, linux/arm64 and darwin/arm64;
darwin/amd64, which the release also ships, has no standard hosted runner, so
nothing runs that archive). It starts when the Release workflow finishes
successfully, and shows in the Actions tab as "Release smoke vX.Y.Z". Each
runner:

- downloads `checksums.txt`, its Sigstore bundle and that platform's archive from
  `releases/download/<tag>/`, checks `checksums.txt` with `cosign verify-blob`
  against the identity in `docs/design/release.md` (the real keyless signature,
  which nothing else exercises before a release), checks that it lists every
  asset the release contract names, and checks the archive against it;
- on Linux, downloads the `.deb`, `.rpm` and `.apk` (a pre-release's names differ
  from its `checksums.txt` lines; `docs/design/release.md` says how) and checks
  that `/usr/bin/treerig` in each is the archive's `treerig`;
- runs the archive's `treerig` through three legs, each with its own scratch
  `TREERIG_HOME` and `TREERIG_CONTROL_HOME` and no terminal, ending in a
  removal that removes nothing (the directory is not a registered worktree): **pin** (`teardown pin --release` with the real cosign,
  `teardown status`, and both "pinned teardown binary" lines of the gate),
  **no pin** (a release removes with itself: no refusal and neither line, and
  `teardown status --json` says `"removal": "this-build"`) and **corrupt pin**
  (the stored binary overwritten, which the gate refuses);
- at a stable tag that is the latest release, also checks
  `releases/latest/download/checksums.txt` and `teardown pin --latest`.

**What each leg expects** is chosen by probing the binary, never by its version
(a snapshot reports `0.0.0-dev+<commit>`): if `BIN help remove` succeeds the
top-level `remove` exists, and the legs use the `remove` row of the table;
otherwise they need `help worktree remove` to succeed and use that row. The
commands and lines for each case are
one table, `cap_table`, near the top of `release-smoke.sh`. A PR that moves or
rewords a command changes its row there, and its own snapshot job passes.
`release-smoke.sh selftest` table-tests that switch against fake binaries (it
checks the shipped table's shape, not its words, so the row is the only edit) and
the checksum check against a corrupted file, with no network or Docker;
go.yml's release snapshot job runs it before the legs, and you can run it
locally. The script also commits the SHA-256 of each v0.1.0 archive (from that
release's `checksums.txt`) for the `docker-old-pin` job; `fetch-old --dir DIR`
downloads one, checks it against that hash and fails, never skips, on any error.

**Running it again.** Use Actions, "Release smoke", Run workflow ("Use workflow
from: main"), and give the tag with its `v`, as `v0.1.0-rc.3` (`validate-tag.sh`
checks it, and a tag without the `v` is refused). The workflow starts only when
the Release run *succeeded*. A re-run of
a failed Release job or run makes a new attempt of the same run (the same run id,
a higher `run_attempt`); when that attempt succeeds the run's conclusion becomes
`success` and GitHub sends a new `workflow_run` `completed` event, so the smoke
run starts by itself, once, for the tag. GitHub's documentation says that the
`requested` activity does not occur on a re-run and does not spell out
`completed`, so if no smoke run appears within a minute of the re-run finishing,
dispatch it by hand. A Release run that fails and stays failed (a failed
`homebrew-tap` job, the last one, and for a stable tag the slowest: it waits for
the tap's bottles) also starts no smoke run; dispatch it. The smoke runs for one
tag are serialised (`concurrency`), never cancelled.

**When Release smoke fails.** The log of the failed job says what; read, in
order, the `release-smoke: …` line that ends it (and, in the run's summary, its
`::error::` annotation), and for a leg the
`release-smoke: FAILED (<leg> leg): …` line, above which each command is shown as
`[<leg>] $ <command>` with its `out|` and `err|` lines and `exit N`. A failure
means the *published release* has a problem; nothing was unpublished.

| What it says | What it means | What to do |
| --- | --- | --- |
| `checksums.txt is not signed by …; do not trust this release` | The signature is missing, or isn't from `release.yml` at that tag. | Don't trust the release. Mark it pre-release or delete it (`gh release delete`, keeping the tag), and find out why: was `release.yml` renamed, was it run from a fork or another ref, was `checksums.txt` replaced? |
| `could not download …` or a 404 | An asset is not there (yet), or GitHub had a hiccup. | Re-run the failed job; the downloads are retried already. If it stays, the release is missing that asset: look at the release page and the Release run. |
| `checksums.txt does not list: …` | A release asset the contract names (`docs/design/release.md`) is missing or renamed. | A file-name template changed (a migration) or GoReleaser skipped a package. Fix forward with a new tag. |
| `… has sha256 …, but checksums.txt lists …` or `… does not match its line` | A download differs from what was signed: the asset was replaced, or the upload was cut. | Re-run once. If it persists, treat the release as untrustworthy, as for a signature failure. |
| `/usr/bin/treerig in … is not the treerig in …`, or `no /usr/bin/treerig in …` | A package carries a different binary from the archive's, or can't be read (the message has the tools' last words). | The release is inconsistent: don't point people at the package, and fix forward. |
| `release-smoke: FAILED (pin leg) …`, `(no-pin leg)`, `(corrupt leg)` | The release's own binary doesn't do what the gate and pin should. | Reproduce it with the same binary: unpack the archive and run `.github/scripts/release-smoke.sh legs --binary ./treerig --version X.Y.Z --keep` (the `--keep` leaves the scratch directory, named at the top of the output, with each command's output). Then fix forward; it is a bug in #146 or the pin. |

**The homebrew-tap job is checked by hand**: the tap's pull request is merged or
closed by its publish workflow, and an anonymous API call is rate-limited on
shared runners, so a check there would be flaky. At a stable tag, confirm in
`sofired/homebrew-tap` that:

- the `treerig-X.Y.Z` pull request is merged;
- the tap's `main` has the new `url` and `sha256` in `Formula/treerig.rb` and a
  `bottle do` block;
- the tap's `publish.yml` run for it is green; and
- `brew install sofired/tap/treerig` installs `X.Y.Z` and `treerig --version` says so.

If any of that is missing, re-run the failed `homebrew-tap` job of the Release
run (see "When the release fails" below); it reuses the tap's branch and pull
request.

The legs are a script, so they run locally against a binary you have, before any
release exists (`.github/scripts/release-smoke.sh help`, and its header, for the
rest). A GoReleaser snapshot is a development build, so give it `--dev-build`
(the no-pin leg then expects the gate's refusal), and `--pin file`, which pins
the snapshot's own `treerig` instead of downloading a release. `--dev-build`,
`--pin file`, `--base-url`, `--no-signature-check` and `--no-packages` are for
local testing only, and the script refuses them under GitHub Actions. The one
exception is `--ci-snapshot`, which allows `--dev-build` and `--pin file` (and
nothing else) for the `release-snapshot` job in `go.yml`, which runs the legs on
every pull request. `release-smoke.yml` uses none of them.

```bash
goreleaser release --snapshot --clean --skip=sign
.github/scripts/release-smoke.sh legs --pin file --dev-build \
  --binary dist/treerig_linux_amd64_v1/treerig \
  --version "$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' dist/metadata.json)"
```

A build with a release version (`-ldflags "-X
github.com/sofired/treerig/internal/brand.Version=0.1.0-rc.3"`) takes `--pin
file` without `--dev-build`. Both use scratch homes under `$TMPDIR` and leave
your own `~/.treerig` and pin alone. `fetch` and `latest` run the same way
against a real tag (cosign 3, curl, and on Linux `dpkg-deb`, `rpm2cpio` and
`cpio` needed).

**When the release fails:**

- Before the GitHub Release exists: fix the cause and re-run the failed jobs.
- After GoReleaser created the release, in the same job (the attestation, say):
  re-run the failed jobs. `release.replace_existing_artifacts` makes GoReleaser
  replace the assets it already uploaded, including the signature bundle (the
  bytes are the same, since a build of one commit is reproducible), and the
  attestation step only adds one. If the repository ever turns on immutable
  releases, assets cannot be replaced: delete the release (`gh release delete
  vX.Y.Z`, keeping the tag) and re-run instead.
- Only the `homebrew-tap` job failed: re-run just that job ("Re-run failed
  jobs"). It reuses the tap's `treerig-X.Y.Z` branch and its open pull request,
  and does nothing if the tap's `main` already has the version. GitHub keeps one
  pending run per concurrency group, so if two releases were tagged while one
  waited on the tap, the replaced run's tap job has to be re-run by hand.
- The tap's pull request fails its checks because the formula no longer builds,
  most often because `go.mod` asks for a newer Go than Homebrew's `go` formula
  has. Wait for Homebrew to catch up, or lower the requirement; the release
  itself is not affected.

`install.sh` is served from `main` (or a tag), not from a release: a change to
it ships when it merges.

**The `trig` alias.** Every install route except the archive links `trig` to
`treerig` (Homebrew, `install.sh`, the packages); `docs/design/release.md`
("The `trig` alias") says how each treats a name clash. The user docs for it
are in `docs/install.md` ("The `trig` alias"). The tap's `Formula/treerig.rb`
is only rewritten for its url and sha256 once it exists, so a formula
published before the alias needs the `install` and `test` changes from
`packaging/homebrew/treerig.rb` applied to the tap by hand, in a pull request
there.

**Trying it without publishing.** Pull requests and pushes to `main` run the
`release-snapshot` job in `go.yml`: shellcheck, `goreleaser check`, a snapshot
build, a second build whose `checksums.txt` must match the first, and
`packaging/verify-snapshot.sh` (every artifact, the files in each, how each
binary was built, that `/usr/bin/treerig` in the host's `.deb` and `.rpm` is the
`treerig` in the host's archive, that both packages link `/usr/bin/trig` to it,
the tap formula rendered into `dist/treerig.rb` from the source archive, and
`install.sh` against the snapshot through a local server, including the `trig`
alias and when it must be skipped). The job also runs the teardown pin flow:
`teardown pin --release` against the snapshot with a real cosign (`TestTeardownPinSnapshot`,
`TestTeardownPinSnapshotTampering`, `TestTeardownPinWithRealCosign` and
`TestTeardownPinWithRealCosignAndNoTrustRoot`). It also pins the snapshot's own
binary and runs it through `remove`'s gate against an empty directory
(`TestSnapshotBinaryThroughTheGate`, with the same `TREERIG_SNAPSHOT_DIST` and
`TREERIG_SNAPSHOT_VERSION`, under `-tags integration`), so the CGO_ENABLED=0,
trimpath release binary proves the exec through `/proc/self/fd`. It uploads the
artifacts and the formula. To do the same locally:

```bash
go install github.com/goreleaser/goreleaser/v2@v2.18.3   # the version both workflows pin
goreleaser check
goreleaser release --snapshot --clean --skip=sign
packaging/verify-snapshot.sh dist

# The pin flow; cosign 3.0.0 or newer on PATH (the job installs v3.0.6). Run it
# after the snapshot build, and after any second build, which `--clean` would wipe.
TREERIG_REQUIRE_COSIGN=1 \
TREERIG_SNAPSHOT_DIST="$PWD/dist" \
TREERIG_SNAPSHOT_VERSION="$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' dist/metadata.json)" \
  go test -race -count=1 -run '^(TestTeardownPinSnapshot|TestTeardownPinSnapshotTampering|TestTeardownPinWithRealCosign|TestTeardownPinWithRealCosignAndNoTrustRoot)$' ./internal/commands/

# The snapshot binary through remove's gate; no cosign needed.
TREERIG_SNAPSHOT_DIST="$PWD/dist" \
TREERIG_SNAPSHOT_VERSION="$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' dist/metadata.json)" \
  go test -race -count=1 -tags integration -run '^TestSnapshotBinaryThroughTheGate$' ./internal/cli/
```

`--skip=sign` is needed because signing wants the release job's OIDC token.

The job sets `TREERIG_REQUIRE_COSIGN=1` and checks the test log, so a missing
cosign or snapshot fails the step instead of skipping, and so does any skipped
test. Leave the variable out locally to skip those tests where cosign is absent;
the tests use a throwaway key and a local server, and make no request to the
internet. The package-hash check reads the `.deb` with `dpkg-deb` and the `.rpm`
with `rpm2cpio` and `cpio`; locally it says "skipped" where a tool is missing,
and under `CI` it fails instead.

Change the GoReleaser version in `go.yml` and `release.yml` together; the
actions in `release.yml` are pinned by commit, and Dependabot
(`.github/dependabot.yml`) moves each pin together with its `# vX.Y.Z` comment.
It opens a weekly pull request for minor and patch updates, a separate one for
each major update, and its own security updates.

The `release-signing` group (cosign-installer, goreleaser-action and attest)
signs and publishes only on a release tag. A pull request's CI installs
cosign-installer and goreleaser-action in the `release-snapshot` job but never
signs. `go.yml`, `release.yml` and `release-smoke.yml` all pin cosign-installer,
by the same commit, and all set `cosign-release:`; they change together, and
`TestCosignPinnedTheSameInAllWorkflows` (`internal/style`) fails if they differ.
Before merging an update to the group, check by hand:

- `goreleaser release --snapshot --clean --skip=sign` still passes;
- the new installer still takes `cosign-release:` and can still install
  `v3.0.6` (read its `action.yml` at the new commit and its release notes).

`cosign-release:` is an input, not an action, so Dependabot leaves it alone;
raise it by hand in all three workflows (`docs/design/release.md`).

## Commit messages

Conventional-commit style: `feat(runtime): …`, `fix(locks): …`,
`docs: …`, `test(registry): …`. Reference an issue when one exists.
