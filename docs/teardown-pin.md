# Teardown pin

Install and check the pinned treerig build that `remove` can run.

A pin keeps code from a branch from running while `remove` takes a
worktree apart ([`design/teardown.md`](design/teardown.md), #85, #146). Whether
you need one depends on the build you run:

| Build | No pin | A pin |
| --- | --- | --- |
| A release (`0.1.0`, `1.2.3`: a version cut from a release tag) | Removes with itself. Nothing to set up. | Removal runs the pinned, verified binary instead. |
| A development build (from source, a snapshot, anything `0.0.0-…`) | **Refuses**, unless `--dev-teardown`. | Removal runs the pinned, verified binary. |

A usable pin wins for every build: it is checked (its sha256, where it lives, who
owns it) and its binary is run in place of the one you invoked, with the same
arguments and environment. A pin that is broken (missing or different binary,
foreign or newer format, no binary for this platform) refuses, whatever the build.
`remove --dev-teardown` removes with the build you invoked and skips
the pin, with a warning.

**When to pin a release.** Pinning means removal keeps running that exact
verified build, even after you upgrade treerig. That is worth having when you
want removal fixed to a version you checked (a shared machine, or a build you
verified by hand), or when you also run development builds and want them to remove
with a release. If you only run releases, you can ignore this page.

## Getting a pin

A development build needs one. Two routes:

1. With cosign 3.0.0 or newer on your `PATH`: `treerig teardown pin --latest`,
   which pins the newest release that is not a pre-release. To pin a specific
   release (a pre-release too), name it: `treerig teardown pin --release 0.1.0`.
2. Without cosign, or offline: verify a download by hand
   ([Verifying a download](install.md#verifying-a-download)), take the
   `treerig` binary's own digest with `sha256sum treerig` (`shasum -a 256
   treerig` on macOS), and run `treerig teardown pin --file ./treerig --sha256
   <that digest> --release <a label>`.

Then `treerig teardown status` shows whether removal will run it.

The pin lives under the control home, in `teardown/`: `pin.json` and the pinned
binaries, each named by its sha256. The control home is `control-home/` under
the treerig root (`~/.treerig` by default) unless `TREERIG_CONTROL_HOME` moves it, and
`treerig doctor` prints it. There is one pin per control home, shared by every
treerig root that uses it. Nothing pins, updates or unpins on its own, and
nothing downloads except `teardown pin --release` or `--latest`, which you run.

## `teardown pin --release` and `--latest`

Download a release, verify it, and pin the `treerig` inside it:

```bash
treerig teardown pin --latest                 # the newest release that is not a pre-release
treerig teardown pin --release 0.1.0          # a version, as the tag without the v
```

`--latest` only finds the version: it reads `releases/latest/download/checksums.txt`
for the version in the archive names, discards it, and then behaves as
`--release` with that version, fetching everything again from
`https://github.com/sofired/treerig/releases/download/vX.Y.Z/`. It never selects a
pre-release, so to pin one, name it with `--release`. If the repository has no
release that is not a pre-release, or cannot be reached, it refuses and says so.
`--release` and `--latest` exclude each other.

Verification needs **cosign 3.0.0 or newer** on your `PATH`. treerig finds it once
and runs that path for both steps, so check what `PATH` finds. It checks
`checksums.txt` with `cosign verify-blob` against the release workflow's exact
identity for that tag
(`https://github.com/sofired/treerig/.github/workflows/release.yml@refs/tags/vX.Y.Z`,
issued by `https://token.actions.githubusercontent.com`), so another tag's
signature does not verify. Only then does it read `checksums.txt`, compare the
archive for your platform with its line there, extract `treerig` (the one regular
entry named `treerig`; a link, an absolute or `..` name, a second `treerig` or none
refuses the archive) and check that it is an executable for this machine. The pin
records the archive digest of all four platforms and the extracted binary's
digest for yours. Downloads are HTTPS only, redirects included, with size limits
(1 MiB for `checksums.txt` and the signature, 100 MiB for the archive) and a
10-minute limit for the lot; your `HTTPS_PROXY` settings apply. Nothing of the
pin is written to the control home until you approve the plan (cosign's own
directories under `<control home>/teardown/cosign/` are made earlier: a cache,
not the pin), which shows the release,
source, signer, the cosign that ran and its version, and your platform's digest.

treerig refuses a cosign that lives inside a checkout (the current one, its
repository, or any registered worktree) or inside the control home, since branch
code could have put it there. What it checks is the current checkout and its
repository, the worktrees that repository lists (`.git/worktrees`, registered
with treerig or not), the worktrees treerig has registered (found through the index
card `up` writes, so one that never ran `up` and is not listed is not checked)
and the control home; if it cannot work these out it refuses. cosign runs with
a fixed environment, not yours: `PATH`, `LANG` and `LC_*`, the `HTTP_PROXY`,
`HTTPS_PROXY` and `NO_PROXY` variables (either case) and `SSL_CERT_FILE` and
`SSL_CERT_DIR`, plus a `HOME`, `TUF_ROOT` and `TMPDIR` of treerig's own under
`<control home>/teardown/cosign/`, so no `COSIGN_*` or `SIGSTORE_*` setting in a
checkout's environment can choose the trust root or switch a check off.
`ALL_PROXY` is not passed. cosign fetches its trust root on the first run and
keeps it there. A cosign elsewhere on a hijacked `PATH` is trusted. A cosign that is an asdf or mise shim is not supported: it needs the `HOME` and variables treerig withholds, so install a cosign binary on `PATH`. Run `teardown pin` from a shell you trust. The pin reaches `github.com`,
`release-assets.githubusercontent.com` (where GitHub redirects the downloads) and
`tuf-repo-cdn.sigstore.dev` (cosign). When cosign fails, treerig says which kind: a
signature or identity failure means do not trust that release; only a trust root
that could not be loaded suggests `cosign initialize` once with network access,
or verifying by hand and using `teardown pin --file`.

Pinning the same release for another platform merges into the pin; any other
release replaces it, a downgrade included, and the plan says so. The pin does not
run the binary: the first time it is executed is by `remove`, which is
also where a filesystem that cannot run programs is reported.

## `teardown pin --file`

Pin a treerig binary you have verified yourself, such as one you built. For a
download, first verify the archive by the steps under
[Verifying a download](install.md#verifying-a-download), then extract `treerig` from it and
take that binary's own digest:

```bash
sha256sum treerig     # macOS: shasum -a 256 treerig
treerig teardown pin --file ./treerig --sha256 <that digest> --release my-build
```

The digest you give approves exactly the bytes you hold: treerig hashes the file,
requires the same digest, and stores those bytes. It also checks that the file is
an executable for this machine (an ELF file on Linux, a Mach-O file on macOS, for
this architecture) and refuses an empty file or a binary for another platform;
beyond that, the digest is the approval. It is a meaningful check only
when the digest comes from a second trusted source, such as your own build; a
digest taken from the file you are about to pin proves nothing more than that
you meant to pin it. `--release` is a label for the pin: letters, digits, `.`,
`_`, `+` and `-`, starting with a letter or digit, at most 64 characters. The
command shows what it will pin and asks `Pin this build for worktree removal?
[y/N]`; only `y` or `yes` followed by Enter pins it, and `--yes` skips the
question but still prints what it pins. Without a terminal, or with `CI` set, it
refuses to ask and says to pass `--yes`, as a script must. A file pin
records only this machine's platform, so another platform pins its own binary.
Pinning again replaces the pin, a downgrade included. There is no unpin: delete
`<control home>/teardown/`.

No signature is checked, cosign is not run, and no program is run. For a file
pin `--release` is only the label. To pin a downloaded release with cosign's
verification, use `--release X.Y.Z` or `--latest` above.

## `teardown status`

Reports whether the pin is intact on this machine: whether it can be read, and
whether the stored binary for this platform exists and has the sha256 the pin
records. It prints the pin on stdout and exits 0 when all is well. The report
ends with a line that says what removal would do:

- `remove: will run this binary`, for an intact pin whose store is
  acceptable;
- `remove: would refuse`, for a broken pin and for a development build
  with no pin; it adds `(see the warning below)` for an intact pin whose store is
  refused, for one of the reasons the command prints as warnings on stderr (a
  control home inside a git work tree, a pin store others can write, a `noexec`
  mount; they appear with `--json` too);
- `remove: will run this build (a release; no pin needed)`, for a
  release build with no pin.

**Exit 0 means removal would run**: the pin is intact and its store acceptable,
or there is no pin and this is a release build, which needs none (stderr then
says so and how to pin one). Everything else exits 1 with its reason on stderr: a
development build with no pin, a pin of a newer format or one treerig did not
write (nothing on stdout), a missing or different binary (the report first), or
an intact pin whose store would be refused (the report, then the warnings).

With `--json` it prints one document instead: `pinned`, `ok`, `removal`,
`release`, `source`, `signer` (absent for a file pin), `pinnedAt`, `platform`,
`binary` (`path` and `sha256`, absent when the state is `none`, and `state`:
`ok`, `missing`, `mismatch` or `none` for a platform the pin has no binary for)
and `running` (`version`, `isPin`: this build is the pinned binary, and
`newerThanPin`). **`removal`** is what `remove` would do and is present
in every case: `"pin"` (run the stored binary), `"this-build"` (no pin, a release
build) or `"refuse"`; the exit code is 0 exactly when it is `"pin"` or
`"this-build"`. `ok` says only that the stored binary matches the pin;
`removal` is the answer to rely on. `mismatch` also covers a stored binary that cannot be read or is
not a regular file; the text form says which. With no pin it prints
`{"pinned": false, "removal": …}`. When the running build is newer than the pinned
release, the text form adds a line on stderr saying to pin again.

## `remove` and the pin

`remove` decides what runs before it does anything else, before it takes a
lock or reads `treerig.toml`. With no pin and no `--dev-teardown`, a release build
removes with itself (relocated into a copy under the control home first, so
deleting its checkout cannot delete the running program), and a development
build refuses. Otherwise:

- With an intact pin it prints `Running the pinned teardown binary <path>
  (release <release>) to remove <this worktree | the worktree X>.` on stderr,
  followed by the newer-build sentence below when it applies, and replaces itself
  with the stored copy. First it asks the stored copy which removal contract it
  speaks, by running it as `teardown run --contract` (one line of output, in the
  pin store's directory, with a short list of environment variables, and given
  30 seconds). A copy that answers `treerig-teardown-run 1` is run as `teardown
  run` with what you asked for: `--yes`, `-v`, `--config <file>`, then `--` and
  the worktree you named, under the program name you invoked it as (`trig` or
  `treerig`). A copy that answers a higher number is refused as newer than this
  treerig (update treerig, or pin a release this build knows), and so is one that
  does not answer in time or answers something treerig does not recognise (pin it
  again). Such a copy does not take `--domain` or `--label-namespace`: with one
  of them treerig refuses before running it, since the copy reads the worktree's
  label namespace from its registration (name the worktree by its UUID or host
  instead). A 0.1.x copy, which answers the probe with an error, is given
  `worktree remove <uuid>` instead, from the main worktree of the repository
  of the worktree you named (or the one you are in), with that worktree's
  `treerig.toml` as `--config` (or the one you gave), `--yes` only if you passed
  it (otherwise the pin asks as before) and `--label-namespace` if you gave one;
  `-v` and `--progress` are never passed, and `--domain` is used to find a
  registered worktree and passed on only for an unregistered one: see below.
  Your environment passes through, without the `LD_*`, `DYLD_*`, `GODEBUG` and
  `GOFLAGS` variables, which change what a
  program loads or how its runtime behaves before its first line runs. The pinned
  binary prints `Running as the pinned teardown binary (version <version>).`, does
  the removal, asks the confirmation, and exits with its own status. The file
  that runs is the one whose sha256 was just checked, not a path that could be
  swapped in between: on Linux it is run through `/proc/self/fd`, so `/proc` must
  be mounted; on macOS, where a file cannot be run through an open descriptor,
  the path is checked again immediately before.
- A pin from before removal worked without a `treerig.toml` (0.1.x)
  still needs one, and treerig gives it one: it finds the worktree you named,
  runs the pin from that repository's main worktree and passes that worktree's
  `treerig.toml` as `--config`, or the `--config` you gave (made absolute
  against where you typed it). When the name is ambiguous or the registry
  cannot be read, or when the main worktree has none and you gave no `--config`,
  or treerig cannot find the main worktree, it refuses before it runs the pin
  and removes nothing: pass `--config <file>`, or pin a newer release. A
  worktree this machine has not registered is named to the pin by the text you
  gave, with your `--domain`, `--config`, `--yes` and `--label-namespace`, from
  where you ran it; the pin reports its own error, `not registered` or
  `No treerig.toml found`, and removes nothing. A relative `TREERIG_HOME` or
  `TREERIG_CONTROL_HOME` is made absolute for the pin, which runs from another
  directory.
- It refuses, removes nothing, and says what to run when a development build has
  no pin; whatever the build, when the pin is of a newer format or not one
  treerig wrote; the stored binary is missing
  or has other bytes; the pin has no binary for this machine's platform; or the
  pin store is not trustworthy, below. When the build you invoked is newer than
  the pin, the refusal says so, as `teardown status` does, and so does the line
  it prints before running an older pin. Its commands run as written: a released
  build names its own version, and a pin that is broken is pinned again from its
  own release, or from its own `--file`.
- **The pin store must be private to you.** The control home is refused when it,
  or its `teardown/` directory, is inside a git work tree. A branch could commit
  its own `pin.json` and a binary named by its sha256, and a `.envrc` could point
  `TREERIG_CONTROL_HOME` at them. The control home, `teardown/`, `pin.json` and
  the stored binary are also refused unless you own them and neither their group
  nor others can write them, which is why `sudo treerig remove` refuses.
  The one exemption is a dotfiles repository whose work tree is your home
  directory: it is recognised from the home directory the user database lists
  for you, never from `$HOME`, which a checkout can set, and only when that is
  the same directory as `$HOME`. Where the database cannot be read (a user not in
  `/etc/passwd` on a Linux release build), there is no exemption, and a control
  home under a home directory that is itself a work tree is refused: set
  `TREERIG_CONTROL_HOME` to a directory outside any work tree. A work tree rooted
  at your real home directory is therefore not guarded. `teardown status` and
  `doctor` report all of this before a removal does.
- **A filesystem that cannot run programs.** If the exec fails with `permission
  denied` or `exec format error`, the control home is probably on a `noexec`
  mount: remount it with `exec`, or move the control home with
  `TREERIG_CONTROL_HOME`. Pinning never runs the binary, so this first shows at
  a removal, but `teardown pin` and `teardown status` warn when they can see
  that the mount is `noexec`.
- A flag error or `--help` still comes from the build you invoked, which
  parses the command line first; neither removes anything.

When a development build has no pin, the refusal says so and gives both routes,
on lines of their own: `treerig teardown pin --latest`, or `treerig teardown pin
--file <a treerig you trust> --sha256 <its sha256> --release <a label>`, with
`treerig teardown pin --help` for both. Every message that tells you to pin says
`treerig teardown pin --latest`, with one exception: a pre-release build (for
example `0.1.0-rc.3`) names its own version
(`treerig teardown pin --release 0.1.0-rc.3`), because `--latest` never selects
a pre-release and would not pin the build you are running. A message about a
broken pin pins that pin again instead: a release pin by its own release, a file
pin by its own `--file`, `--sha256` and `--release`.

### What counts as a release build

One strict rule decides (`semver.IsPublishedRelease`): the version is a release
version such as `0.1.0` or `0.1.0-rc.2`, with no `+build` part, not `0.0.0` in
any form, and not the tail `git describe` adds past a tag
(`0.1.0-rc.2-5-gabc1234`, with or without `-dirty` or `-broken`). Release
GoReleaser archives and Homebrew's formula (which stamps the tag's version) stamp
such a version; a plain `go build` or `go
install` reports `0.0.0-dev`, and a snapshot `0.0.0-dev+<sha>`, so they are development
builds. A version stamped by any other means (by hand, by `-ldflags` or `GOFLAGS` from an
environment a branch controls such as direnv, mise or a devcontainer, or by a
build wrapper) that looks like a release is treated as one, and with no pin that
build removes with itself. treerig does not defend against that; a pin does,
because a usable pin overrides the rule for every build. `treerig --version` prints
`0.0.0-…` for a development build. Do not `go build` a branch in a shell whose
auto-loaded environment you have not reviewed; install from a release.

`remove --dev-teardown` removes with the build you invoked instead (any
build, release or development, pinned or not), for work on removal itself. It
prints a warning on every run naming its version and sha256 (`unknown` when the
build cannot be read, in which case it goes on). It is a per-invocation flag and
nothing else: no setting, no `treerig.toml` key, no environment variable, and
nothing remembers it. The pinned binary itself refuses it.

`v0.1.0-rc.2` predates this check (`v0.1.0-rc.3` and later have it). A pin made
from `rc.2` is safe: it runs the old relocation of its own bytes and then
removes, and those are the pinned bytes, so nothing unpinned runs. Pin a release
with the check, such as the latest, to have the pinned binary enforce it too.

## What it does not protect against

The pin is meant to keep unreviewed branch code from running as treerig during a
removal. It does not protect against a hostile process running as you with write
access to the control home, which can rewrite the pin as easily as anything else
there, and a file pin is exactly as trustworthy as the digest you checked.
