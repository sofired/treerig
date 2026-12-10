# The v0.1.0 state corpus

What the v0.1.0 release wrote, kept so that every pull request reads it back
with the current build (`TestV010StateCorpus` in
`internal/cli/v010_state_corpus_integration_test.go`, #277). Nothing here is
edited by hand: `internal/cli/testdata/regenerate-corpus.sh` makes it, with
the command under "Regenerating" below.

- **Tag:** `v0.1.0`, the `linux_amd64` archive `treerig_0.1.0_linux_amd64.tar.gz`.
- **Archive SHA-256:** `21c70514e8da0b64d6275f99f0f1cd186081fc587244f0de270e4b1e08d3fae1`,
  the `old_sha256 linux_amd64` that `.github/scripts/release-smoke.sh` commits. The
  script checks the archive against it, and the binary against the archive, before it
  runs anything.
- **Script:** `internal/cli/testdata/regenerate-corpus.sh`. It runs the v0.1.0
  binary, never this tree's build, in scratch roots, against the shell fake Docker in
  `../fakedocker/docker`, then copies the state out and scrubs it. It is made on
  `linux_amd64` only (the pin holds that platform's header).

## Regenerating

```sh
internal/cli/testdata/regenerate-corpus.sh --dir DIR            # downloads, then regenerates
internal/cli/testdata/regenerate-corpus.sh --dir DIR --offline  # DIR already holds the release
```

`DIR` is where `.github/scripts/release-smoke.sh fetch-old --dir DIR` puts the release
(`DIR/dl/<archive>`, `DIR/bin/treerig`); the script runs that fetch itself unless
`--offline`, and checks the archive against the SHA-256 above and the binary against
the archive before it runs anything. The command rewrites `testdata/v0.1.0/` in place;
review the diff, which should be empty unless the script changed.

## What is here, and how each record was made

| Path | Record | Made by |
| --- | --- | --- |
| `treerig-home/control-home/.treerig-control-home` | the control-home marker (`format 2`) | `up` |
| `worktree/git-treerig/{repository-id,worktree-id}` | the identity markers (the worktree's `.git/treerig`) | `up` |
| `treerig-home/control-home/repositories/*/worktrees/*.json` | a registration, with its port pins | `up` |
| `treerig-home/control-home/repositories/*/shared/mailpit.json` | a shared-service record | `up` of a worktree whose `treerig.toml` declares the shared service |
| `treerig-home/router/state.json` | the router's state | `up` |
| `treerig-home/**/*.holder`, `treerig-home/**/lock*` | released lock holder records (registry, shared, worktree, router) | `up` |
| `held/worktree.holder` | a lock holder record **held** by a running command | a second `up`, copied while its `compose up` parked in the fake daemon, then killed |
| `treerig-home/control-home/repositories/*/instances/*/index.json` | an index card | `up` |
| `treerig-home/control-home/teardown/{pin.json,<sha256>}` | the teardown pin and its store | `teardown pin --file` |
| `backup/` | a backup bundle | `backup`, whose hook (`worktree/hooks/backup`) writes the bundle |
| `docker-label-format` | the Docker label format v0.1.0 stamped (`format 1`), read from the override file it wrote | the script |
| `treerig-home/settings.toml` | the port range the run used | the script |
| `worktree/{treerig.toml,compose*.yaml,hooks/}` | the worktree's own files | sources, committed as they are |

Not state, so not copied: the route files, the router's stack file and index page,
the override files, the scratch probe directories. The empty lock files are kept.

## What differs from a real v0.1.0 machine

- **The pinned file is a 64-byte, header-only ELF** (`teardown/<sha256>`), not the
  v0.1.0 binary: the pin accepts only an executable of this platform, and the binary
  is 11 MB. `pin.json` is what v0.1.0 wrote for it.
- **The backup bundle holds what the corpus's hook wrote** (`dump.sql`, `manifest`):
  v0.1.0 puts nothing of its own in a bundle, whose contents are the hook's.
- **No removal marker.** v0.1.0 does not write one: a `worktree remove` that fails
  at `compose down` leaves the registration, the card and the override file as they
  were (docs/design/state.md, "Removal marker"). The marker arrived after v0.1.0, so
  the corpus holds none, and `stateformat.RemovalMarker` has no corpus check until a
  version that writes one gets its own directory.
- **The pin is a file pin** (`teardown pin --file`): its signer, checksums and
  archive digest are empty and it holds one platform. The shape of a `--release` pin,
  which 0.1.x users hold (signed checksums, an archive digest per platform), is not
  covered here.
- **The ELF stand-in cannot answer the `--contract` probe** of #210; that is #210
  step 3's fixture.
- **Platform-bound:** `doctor`'s `teardown pin` line reads `release 0.1.0 (linux_amd64),
  binary intact` on linux/amd64 only; elsewhere the test expects the warning that the
  pin has no binary for the platform. v0.1.0 writes a pin for the platform it runs on,
  so the other three cannot be recorded offline.
- Nothing is hand-edited: every file is what v0.1.0 wrote, scrubbed (below).

## What the script scrubs

So that a regeneration produces the same bytes: the scratch path becomes `FIXTURE`
(the test rewrites it to its scratch root); the repository and worktree UUIDs become
the ones of `internal/cli/testdata/output` (`a08b4892-…`, `2b41d9d4-…`), in file
contents and in names; ports become fixed numbers inside the range
`30000-30999`; timestamps, process ids, the host, machine and boot ids and the lock
file's device and inode become fixed values. The readers check none of those values;
they check the formats.

## Adding a version

A migration's pull request runs the script with its own build, which adds the next
version's directory and keeps this one:

```sh
go build -o "$PWD/treerig-next" -ldflags "-X github.com/sofired/treerig/internal/brand.Version=<next>" ./cmd/treerig
internal/cli/testdata/regenerate-corpus.sh --binary "$PWD/treerig-next" --version <next>
```

After that version is tagged, whoever cut the release runs the same command on the
release binary, by hand (no workflow does it), to replace `testdata/v<next>/` with
what the release wrote. The test reads every
`v[0-9]*` directory, and the current format of each store has to be in one of them
(docs/design/state.md, "Adding a migration"); the older directories and the reader for
the previous format stay.
