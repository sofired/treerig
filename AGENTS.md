# AGENTS.md

Guidance for AI coding agents working on treerig. Human contributors should
start with [`CONTRIBUTING.md`](CONTRIBUTING.md), which this file builds on;
where the two disagree, `CONTRIBUTING.md` wins.

## What this project is

treerig gives every Git worktree a durable identity, its own Docker Compose
project and data directory, and a routed hostname on a shared local router.
Removing a worktree tears down everything it owned, and only what it can prove
it owned.

The build lives in `cmd/treerig` (the entry point) and `internal/` (everything
else).

## Setup and checks

Toolchains: the Go version in `go.mod`. Docker is needed only for the Docker
integration suites.

```bash
gofmt -l cmd internal # must print nothing
go vet ./... && go vet -tags integration ./...
go test -race ./...
go test -race -p 1 -timeout 20m -count=1 -tags integration ./...
CGO_ENABLED=0 go test ./...
```

The integration runs use `-p 1` (one package at a time): the Docker suites pick
the router's index and ping ports from a deterministic hash start, so packages
running in parallel collide. `-timeout 20m` replaces Go's 10-minute per-package
default: `internal/commands` takes about 5 to 7 minutes under `-race` on CI and
about 12 on a slower machine, and keeps growing, so the default is too tight. A
timeout panic skips `t.Cleanup`, which can leave Docker resources behind: only
some suites, such as the router's, sweep what an earlier run abandoned.
`-count=1` stops Go from replaying a cached pass, which would never reach the
Docker daemon.

`CONTRIBUTING.md` has the full list (staticcheck, the `CGO_ENABLED=0`
integration run, the streams contract against a built binary). Run these
checks before saying a change is done, and report what you ran and what it
printed.

## Repository map

- `cmd/treerig`, `internal/`: the build. One package per concern.
- `docs/*.md`: the user documentation (install, getting started, concepts,
  routing, configuration, `doctor`, JSON output and the rest).
- `docs/design/state.md`: which stored state carries a format version, the
  newer-format refusal, and how a migration is added.
- `docs/design/teardown.md`: the teardown pin, a trusted teardown binary
  installed and verified by `treerig teardown pin`, and the removal gate that
  runs it (#146).
- `docs/design/locks.md`, `docs/design/config.md`, `docs/design/release.md`,
  `docs/hooks.md`: design notes (locks; the config file, its JSON Schema and
  examples; the release assets and signing identity) and the hook protocol.
- `docs/brand/`: the visual identity (mark, 16 px file, lockups, colour, type,
  voice), its generator `source/build.py` (don't hand-edit the SVGs), and the
  decisions behind it.

## Rules that are easy to break

These come from `CONTRIBUTING.md`. Changes that
break them are not merged.

- **Ownership before removal.** Anything that removes a resource proves it
  belongs to the worktree first, by its ownership labels, never by its name.
- **Locks are never cleared by age alone.** Recovery is explicit and checked.
- **Storage names are a contract.** `internal/brand`'s values name things on
  disk and in Docker — see its own tests. Changing one is a migration, not a
  rename.
- **Only the entry point reads the environment.** Library code receives argv
  names, the working directory and environment values as parameters.
  `internal/style`'s `TestOnlyTheEntryPointReadsTheEnvironment` fails on the
  environment readers it lists, outside `cmd/treerig` and test files, unless
  its allow-list names the use and says why. In a test file it fails on
  `os.Environ` and `syscall.Environ`: use `internal/testenv`.
- **No new "checkout".** Write *worktree*, *directory* or *environment*
  instead, and remove an existing "checkout" from code or text you are
  rewriting anyway. Git's own `git checkout` and `actions/checkout` stay.
- **The frozen goldens are hand-maintained fixtures.**
  `internal/cli/testdata/golden` and `internal/cli/testdata/output` pin
  exact CLI output; a difference from them is a change to review, not
  something to record elsewhere.
- **Go style:** no naked returns; no spike markers, and every `TODO` names an
  issue, as `TODO(#issue)`; temp directories that meet path comparisons come
  from `registrytest.TempDir`; helper processes park with a sleep loop, never
  `select {}`; every new function, test helpers included, has a doc comment
  (`Test*` functions are exempt). `internal/style` enforces the first three.

## Running things safely

- The Docker integration suites remove whatever a killed run left behind.
  Run one of them at a time on a machine.
- `remove` on a development build (what every build here is: a plain
  `go build` reports `0.0.0-dev`) refuses without a pinned teardown binary
  (#146); a release build removes with itself. So a suite or a hand trial that
  removes through a built binary pins that binary first, in the same scratch
  root (`shasum -a 256` where there is no `sha256sum`, as on macOS):

  ```sh
  digest=$(sha256sum BIN | cut -d' ' -f1)
  BIN teardown pin --file BIN --sha256 "$digest" --release LABEL --yes
  ```

  Or add `--dev-teardown` to the removal, which warns on every run. A pin that
  exists is used by every build, release builds included, and a test that wants
  the release path builds with `-X …/brand.Version=0.1.0-rc.3` and pins nothing.

  Once a pin exists the gate also refuses a control home inside a git work tree
  and a pin store that is not private to you, so a scratch `TREERIG_HOME` or
  `TREERIG_CONTROL_HOME` lives outside every checkout (a temp directory does).
  The gate does nothing under `cli.Main` and hand-built Envs (their
  `Executable` and `Exec` are nil), so unit tests and in-process tests are
  unaffected. `remove --dev-teardown` removes with the invoked build and
  warns on every run; never make it a setting, a `treerig.toml` key or an
  environment variable (`internal/style` checks). Never touch the real pin under
  `~/.treerig/control-home/teardown/`.
- To try a build by hand, give it a scratch home so it doesn't touch the
  registered worktrees of the person you're working for. `TREERIG_HOME` is the
  treerig root — `settings.toml` (#79), the router's own state and lock, and
  (unless `TREERIG_CONTROL_HOME` overrides it) the control home all live under
  it (#80). A scratch `TREERIG_HOME` also moves the router's state and lock,
  but not the router itself: there is one router container per Docker
  daemon, whichever home starts it. `up` and `router up` refuse to touch a
  router another treerig root started (#82), but `router down` stops it from
  anywhere. Ask before starting or stopping it by hand.
- A scratch `TREERIG_HOME` has its own registry, which cannot see the pinned
  loopback ports (#119) of the real worktrees. Before the first `up` there,
  write `[ports]` / `range = "30000-30999"` into its `settings.toml`, so the
  trial never takes a port a real worktree holds, and `chmod 600` the file (a
  umask of 002 makes it `0664`, which treerig refuses).

## Commits and pull requests

- Conventional commits: `feat(runtime): …`, `fix(locks): …`, `docs: …`,
  `test(registry): …`. Reference an issue when one exists.
- One concern per pull request. Say in the description what you ran.
- **Small pull requests.** Each stays under 1,500 changed lines and 100 files,
  tests, goldens and docs included: past those the review bot cannot approve
  it and CodeRabbit skips it. Size an issue before writing code; if it will
  not fit, propose a split into pull-request-sized steps and agree it first,
  and stop to split a pull request that grows past the limits. The policy is
  `CONTRIBUTING.md`, "Pull request size". The help text of a global flag is
  in about 100 goldens: change it only in a pull request of its own.
- **Issues** have a description (with a design link, if there is one), a
  task list, the docs and goldens they change, a size (with pull-request steps
  when it won't fit in one), and a testable "Done when" (`CONTRIBUTING.md`,
  "Issues"). Name code by symbol or message, not by line number.
- **User-visible changes** add their line to the upgrade notes
  (`docs/upgrading-to-1.0.md`) and the changelog (`CHANGELOG.md`) in the same
  pull request, or the description says "No user-visible change"
  (`CONTRIBUTING.md`, "User-visible changes"). A command's one-line help is
  written final when the command changes.
- Update the README, the pages under `docs/` (`docs/hooks.md` among them) or
  `CONTRIBUTING.md` in the same pull request when the behaviour they describe
  changes.
- CI (`go.yml`) runs on pull requests, the merge queue, pushes to `main` and
  nightly; a pushed branch without a pull request gets no CI run. A pull
  request runs macOS without `-race` and a Markdown-only one runs only the
  `docs` job; the merge queue runs everything for a code change
  (`CONTRIBUTING.md`, "CI"). The one required check is `ci`.
- CodeRabbit reviews every pull request under its 100-file limit. Before
  marking one ready, answer each of its findings with a fix or a reasoned
  reply on the pull request. The merge queue tests a pull request against
  `main`, so merge `main` in only to resolve a conflict; when a pull request
  merges, check whether a stacked one now needs retargeting.
- Pull requests are usually squash-merged, and GitHub deletes the head
  branch on merge. Delete your local branch and its worktree yourself, and
  run `git fetch --prune` to drop the remote-tracking ref. `git branch
  --merged` and `git cherry` can't tell that a squash-merged branch has
  landed, so check its pull request's state instead.
