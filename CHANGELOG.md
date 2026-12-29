<!--
A pull request that changes what a user or a script sees adds one line to
"Unreleased" (CONTRIBUTING.md, "User-visible changes"): under Breaking if it can
break a script or a habit, otherwise under Added, Changed or Fixed, in pull
request order. The line links the pull request and, when breaking, its section
of docs/upgrading-to-1.0.md. A release renames "Unreleased" to its version and
date, starts a new one, and adds its compare link. On a merge conflict, keep
both sides' lines.
-->

# Changelog

Notable changes to treerig, newest first. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and treerig uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html): until 1.0 any
release may change commands, output and exit codes. [Upgrading to
1.0](docs/upgrading-to-1.0.md) says what to do instead.

## [Unreleased]

### Breaking

- Plain notices lose the `[treerig]` prefix; errors and warnings keep it
  ([#221](https://github.com/sofired/treerig/pull/221);
  [upgrading](docs/upgrading-to-1.0.md#output)).
- `--config` is refused by a command that reads no `treerig.toml`, and `-V`
  works only before a command; help is grouped, with `help --all` for the rest, and
  `-v` and `--progress` are on every command
  ([#222](https://github.com/sofired/treerig/pull/222);
  [upgrading](docs/upgrading-to-1.0.md#flags)).
- `worktree remove <worktree>`, `worktree unlock` and the completion of worktree
  names work without a `treerig.toml` (`worktree remove` run by a 0.1.x
  teardown pin still needs one), and a `--config` naming a file that isn't
  there is an error for every command
  ([#223](https://github.com/sofired/treerig/pull/223); upgrading:
  [flags](docs/upgrading-to-1.0.md#flags),
  [teardown pin](docs/upgrading-to-1.0.md#teardown-pin)).
- A `treerig.toml` is found only inside the repository you run in: discovery
  stops at the nearest directory with a `.git` entry, so one in a directory
  above several repositories is no longer found, nor is one in a source tree
  with no `.git` (a tarball, a `git archive`) or past a nested repository, and
  `config validate` and `config show` outside a repository need `--config`;
  a `treerig.toml` that treerig finds is now reported by its physical path
  when the working directory is reached through a symbolic link (hooks'
  `TREERIG_ROOT`), while a path given with `--config` is used as given
  ([#290](https://github.com/sofired/treerig/pull/290);
  [upgrading](docs/upgrading-to-1.0.md#where-treerigtoml-is-found)).
- `worktree remove` asks the pinned teardown binary which removal contract it
  speaks before it runs it: a pin that answers a newer contract, does not answer
  within 30 seconds, or answers something treerig does not recognise is refused
  with nothing removed, and a pin that speaks the contract is not given
  `--domain`, which is refused
  ([#297](https://github.com/sofired/treerig/pull/297);
  [upgrading](docs/upgrading-to-1.0.md#teardown-pin)).
- `worktree remove` through a 0.1.x teardown pin finds the worktree itself and
  runs the pin from its repository's main worktree as `worktree remove <uuid>`
  with `--config`, instead of passing your arguments on; the "may need a
  `treerig.toml`" sentence is gone
  ([#301](https://github.com/sofired/treerig/pull/301);
  [upgrading](docs/upgrading-to-1.0.md#teardown-pin)).
- One set of state words in text and JSON, with `removing` for a worktree being
  removed ([#225](https://github.com/sofired/treerig/pull/225);
  [upgrading](docs/upgrading-to-1.0.md#state-words)).
- `status` shows each service's URL and the router's state, and takes a
  worktree; `urls` is a stub that exits 1, and a `treerig.toml` must be a
  regular file ([#226](https://github.com/sofired/treerig/pull/226);
  upgrading: [commands](docs/upgrading-to-1.0.md#if-you-ran-x-run-y),
  [flags](docs/upgrading-to-1.0.md#flags)).
- `list` replaces `worktree list` and `index`, across every repository with
  `--all` and as one `--json` document; the old commands are stubs that exit 1,
  `list` exits 1 when Docker doesn't answer, and treerig's own Git reads ignore
  `GIT_DIR` and the like ([#228](https://github.com/sofired/treerig/pull/228);
  upgrading: [commands](docs/upgrading-to-1.0.md#if-you-ran-x-run-y),
  [exit codes](docs/upgrading-to-1.0.md#exit-codes),
  [Git](docs/upgrading-to-1.0.md#git)).
- Output is quiet by default: Docker Compose's progress shows with `-v`, every
  hook's output goes to stderr, `backup` prints its bundle's path on stdout,
  and `down` exits 0 in a worktree that isn't registered and 124 when Docker
  doesn't answer ([#229](https://github.com/sofired/treerig/pull/229);
  upgrading: [output](docs/upgrading-to-1.0.md#output),
  [exit codes](docs/upgrading-to-1.0.md#exit-codes)).
- The last line of `teardown status` reads `remove: will run this binary`,
  `remove: would refuse` or `remove: will run this build (a release; no pin
  needed)`, not `worktree remove: …`
  ([#335](https://github.com/sofired/treerig/pull/335);
  [upgrading](docs/upgrading-to-1.0.md#output)).
- `worktree remove` is a stub that names `remove` and exits 1
  ([#338](https://github.com/sofired/treerig/pull/338);
  [upgrading](docs/upgrading-to-1.0.md#if-you-ran-x-run-y)).
- A treerig root (`TREERIG_HOME`) that another user owns or that its group or
  others can write, with or without the sticky bit, is refused, and so is a
  `settings.toml` in it that another user owns, that its group or others can
  write, or that is a symbolic link or not a regular file; the refusal says what
  is wrong and what to do
  ([#356](https://github.com/sofired/treerig/pull/356);
  [upgrading](docs/upgrading-to-1.0.md#the-treerig-root)).
- `remove`, `shared down --volumes` and `teardown pin` ask a `[y/N]` question
  (`Remove feature-login.acme.localhost? [y/N]`) where they asked for a typed
  hostname or phrase: only `y` or `yes` followed by Enter goes ahead, anything else
  prints `Cancelled; nothing changed.` and exits 1, and what was typed before
  the question is discarded. A prompt needs stdin and stderr to be terminals and
  `CI` unset, or the command says to pass `--yes`, which now prints the plan too
  ([#358](https://github.com/sofired/treerig/pull/358);
  [upgrading](docs/upgrading-to-1.0.md#confirmations)).
- `remove` takes no `--label-namespace`: it reads the Docker label namespace
  from the worktree's registration, then its index card, then, when you run it
  from inside the repository that created the worktree, its `treerig.toml`, and
  when none has it says to run `treerig remove` from inside that repository
  ([#360](https://github.com/sofired/treerig/pull/360);
  [upgrading](docs/upgrading-to-1.0.md#flags)).

### Added

- Name a worktree by its UUID, host, path or slug (`worktree remove` run by a
  0.1.x teardown pin takes only a slug or UUID); completion offers the shortest
  unique name ([#224](https://github.com/sofired/treerig/pull/224)).
- `remove` (alias `rm`) removes a worktree's environment and keeps its
  directory
  ([#332](https://github.com/sofired/treerig/pull/332);
  [upgrading](docs/upgrading-to-1.0.md#if-you-ran-x-run-y)).

### Changed

- The docs state the minimum Git, 2.36, which 0.1.0's `doctor` already
  required, and how to get a newer one on Ubuntu 22.04, whose Git is 2.34; the
  hint for a worktree whose directory is missing and that Git does not call
  prunable no longer says "Git 2.31 or newer says so"
  ([#357](https://github.com/sofired/treerig/pull/357);
  [upgrading](docs/upgrading-to-1.0.md#git)).
- `doctor` requires Docker Compose 2.24.6 or newer, up from 2.21: older
  versions drop one of the router's two loopback entries and routes answer 502
  ([#344](https://github.com/sofired/treerig/pull/344);
  [upgrading](docs/upgrading-to-1.0.md#docker-compose)).
- The overview page, the hint in `list` and `doctor` for a worktree Git no
  longer lists and that has no recorded directory, and the errors for an
  invalid worktree identity marker or an unusable removal marker say `treerig
  remove`, not `worktree remove`
  ([#334](https://github.com/sofired/treerig/pull/334)).
- An invalid repository identity marker says to put back the repository's
  UUID, which `treerig list --all --json` shows as `repositoryId`, not to move
  the file aside, which would orphan its worktrees' registrations
  ([#334](https://github.com/sofired/treerig/pull/334)).
- The messages and hints of `list`, `doctor`, `status`, `backup`, `dev`, `up`,
  `teardown` and an interrupted removal say `treerig remove`, not
  `worktree remove` ([#335](https://github.com/sofired/treerig/pull/335)).
- The help of `dev`, `backup`, `route`, `shared down` and `teardown` says
  `treerig remove`, not `worktree remove`
  ([#336](https://github.com/sofired/treerig/pull/336)).
- The help text of `-h`, `-v`, `--progress` and `-V` reads as the first screen
  of 1.0's help does ([#285](https://github.com/sofired/treerig/pull/285)).
- `up`, `dev` and `route add` wait for the router to load a route before
  printing it, usually about two seconds, about ten when a route never loads; a
  service that isn't answering yet, or a route that never loads, is still
  printed with a note on stderr, and `route add` keeps the route and exits 0
  ([#346](https://github.com/sofired/treerig/pull/346);
  [upgrading](docs/upgrading-to-1.0.md#output)).
- `backup` without a directory writes under the treerig root
  (`backups/<worktree UUID>/<timestamp>`, with a manifest beside it), so
  `remove` keeps it; bundles a 0.1.x `backup` wrote under a worktree's home are
  still deleted by `remove`
  ([#353](https://github.com/sofired/treerig/pull/353);
  [upgrading](docs/upgrading-to-1.0.md#backup-and-restore)).
- `restore` of a bundle in the default backup store says what its manifest
  records, or warns that the manifest is missing, unusable or another worktree's,
  and refuses a manifest from a newer treerig
  ([#355](https://github.com/sofired/treerig/pull/355);
  [upgrading](docs/upgrading-to-1.0.md#backup-and-restore)).

### Fixed

- `doctor` reports a worktree whose identity marker cannot be read as one
  `unknown` line; `status --json` `detail` can hold `exited 137, cause not read`
  or `exited` ([#294](https://github.com/sofired/treerig/pull/294);
  [upgrading](docs/upgrading-to-1.0.md#json)).
- A pinned port that another process holds says what the check saw
  ([#237](https://github.com/sofired/treerig/pull/237)).
- A lock recovery no longer refuses over an unrelated process, such as an
  SSH session on macOS, that has an empty argument
  ([#300](https://github.com/sofired/treerig/pull/300)).
- A closed stdout or stderr (`treerig up 2>&1 | head -5`) no longer ends a
  command partway through its work: output is dropped, the command finishes
  with its own exit status, and a `dev` session ends with exit 0
  ([#333](https://github.com/sofired/treerig/pull/333);
  [upgrading](docs/upgrading-to-1.0.md#output)).
- A `teardown pin` that cannot save the pin, a pin that cannot be read and a
  failed locking test print their cause once, on the "caused by" line, not
  also in the message
  ([#339](https://github.com/sofired/treerig/pull/339);
  [upgrading](docs/upgrading-to-1.0.md#output)).
- `backup`'s help says the bundle's path is printed on stdout, where `backup`
  prints it ([#350](https://github.com/sofired/treerig/pull/350)).
- `status` and `list` give the same state for a service that is declared but
  not routed and was never started: `up` records every declared service in the
  worktree's card, and a card written before is read until the next `up`
  rewrites it; a project of more than 256 services, or whose service names
  would make the card larger than 128 KiB, still gets a card of the routed
  services only, with a warning
  ([#352](https://github.com/sofired/treerig/pull/352);
  [upgrading](docs/upgrading-to-1.0.md#stored-state)).

## [0.1.0] - 2026-10-21

The first release. Its notes are on the
[release page](https://github.com/sofired/treerig/releases/tag/v0.1.0).

[Unreleased]: https://github.com/sofired/treerig/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/sofired/treerig/releases/tag/v0.1.0
