# The 0.1.x fixtures of the teardown gate

What the two releases without a stable `teardown run` answer, kept so that the
gate's probe is tested against the real thing (#210, step 3b;
`docs/design/teardown.md`, "The probe"). `TestOldPinFixtures` and
`TestOldPinReleaseHashes` in `internal/commands/teardown_oldpin_fixture_test.go`
read them. The `contract/`, `help/`, `version/`, `teardown-run-help/` and
`worktree-remove-help/` recordings are made by `regenerate.sh`, never edited by
hand; `README.md`, `release.txt` and `regenerate.sh` are hand-written.

| Directory | Tag | Archive | Archive SHA-256 |
| --- | --- | --- | --- |
| `v0.1.0/` | `v0.1.0` | `treerig_0.1.0_linux_amd64.tar.gz` | `21c70514e8da0b64d6275f99f0f1cd186081fc587244f0de270e4b1e08d3fae1`, the `old_sha256 linux_amd64` that `.github/scripts/release-smoke.sh` commits (a test checks the two agree) |
| `v0.1.0-rc.3/` | `v0.1.0-rc.3` | `treerig_0.1.0-rc.3_linux_amd64.tar.gz` | `acee54c0516bb810e1fc85a386c2b68112d978f53dc1de761abaa4354c30d9a4`, copied from that release's `checksums.txt` (`release-smoke.sh` holds no hash for a pre-release) |

Each directory holds `release.txt` (the tag, the archive and its SHA-256: the
values the script checks the download against) and one directory per recorded
command, with the process's `exit` code, `stdout` and `stderr`:

| Directory | Command |
| --- | --- |
| `contract/` | `treerig teardown run --contract`: exit 1, nothing on stdout, `unknown flag: --contract` on stderr, which is why the probe's third row is the 0.1.x path |
| `help/` | `treerig --help` |
| `version/` | `treerig --version` |
| `teardown-run-help/` | `treerig teardown run --help`: exit 0 and `teardown`'s own help, which is why the gate never asks `--help` |
| `worktree-remove-help/` | `treerig worktree remove --help`: the flags a 0.1.x pin has, which every flag the gate hands it must be among |

The first release with a gate and no `teardown run` is `v0.1.0-rc.3`
(`v0.1.0-rc.2` predates the gate). Both answer the probe alike, since the probe
reads the binary and never the label.

## Regenerating

```sh
internal/commands/testdata/oldpin/regenerate.sh --dir DIR            # downloads, then regenerates
internal/commands/testdata/oldpin/regenerate.sh --dir DIR --offline  # DIR already holds both archives
```

`DIR` starts empty (or absent): the script itself makes `DIR/<tag>/dl/` (the
archive, downloaded from the release when it is missing or wrong) and
`DIR/<tag>/bin/` (the binary extracted from it). It checks each archive against
the SHA-256 in `release.txt` and each binary against its archive before it runs
anything.

v0.1.0's hash is the `old_sha256` that `release-smoke.sh` commits, and the script
checks `release.txt` against it. rc.3's is copied from that release's
`checksums.txt`; its signature was not checked, so a wrong copy fails closed (the
download is refused) and cannot make a bad archive pass.

The binaries are run only with `teardown run --contract`, `--help`, `--version`,
`teardown run --help` and `worktree remove --help`, under `env -i` with a scratch
home, never `~/.treerig`. The recordings are written to a scratch directory and
staged beside this one; only when both releases succeeded are they moved in. A
failure during that last move can leave a mix of old and new recordings, which
`git status` shows: restore the directory with `git restore` and run it again. It
runs on `linux_amd64` only, the platform whose archive hashes are committed.
Review the diff, which should be empty.
