# Teardown pin

`worktree remove` of a development build runs a pinned, trusted build of treerig,
never the code of the build that was invoked (#85); a release build removes with
itself unless a pin exists, and a pin always wins (decision 10). This note says where the pin lives, what it
holds, how it is installed and verified, how removal uses it, and what it does
not protect against. The pin is stored state, so it follows `state.md`.

**Status.** Everything here exists. The pin store, `treerig teardown pin` in all three
forms (`--release X.Y.Z`, `--latest` and `--file`) and `teardown status` (steps 2 to 4),
the `release-snapshot` job that pins the snapshot with a real cosign and checks the
packages' binaries (step 5), and the removal gate with `--dev-teardown` (step 6,
#146): `worktree remove` runs the stored copy of the pinned binary when a usable
pin exists, whatever the build; with no pin a release build removes with itself
and a development build refuses. The pin command in the messages below is `treerig teardown pin
--latest` (a pre-release build names its own version instead; see "The pin
command"). It was `--release X.Y.Z` while the repository had only pre-releases;
the first release that is not a pre-release, `v0.1.0`, switched it, in
`internal/commands/pincommand.go`, the one file that names the pin command, and
in the goldens that quote it. The first pre-release, `v0.1.0-rc.2`, predates the
gate; `v0.1.0-rc.3` is the first that contains it, and the cross-platform smoke
test in #147 runs on it. A pin made from `rc.2` is a pinned child without the
gate (see "Bootstrap"). The strings step 6 changed are listed under "Order of
work".

**Status of the 1.0 rework (#210).** Decision 1 of the 1.0 command line widens
what the pin does, and "The `teardown run` contract (#210)" specifies how: a
stable hidden `teardown run`, a probe that asks the pin which contract it speaks,
and the 0.1.x fallback. Everything else in this note is as built; that section
says, paragraph by paragraph, which part is today and which is target, built by
#210's steps 2a to 4b, with the contract frozen in step 5 ("Order of work").
Steps 2a and 2b are built: the hidden `teardown run` exists, does `worktree
remove`'s removal and goes through the gate when a person runs it, and
`teardown run --contract` answers the probe. Step 3a is built too: the gate
probes the pin, hands a contract-1 pin the stable argv and refuses what the
probe's table refuses. Step 3b is built too, in two pull requests: the gate
hands a 0.1.x pin `worktree remove <uuid>` from the target's main worktree, and
the recorded answers of v0.1.0 and `v0.1.0-rc.3` are the fixture for it. Where
"How `worktree remove` uses it" says what the pinned child is given, that is the
gate as built.

## Decisions

| # | Decision |
| --- | --- |
| 1 | The commands are `treerig teardown pin` and `treerig teardown status`. |
| 2 | Downloads are verified by a cosign shell-out; `--file --sha256` serves users without cosign. No `gh attestation` check, and sigstore-go is not embedded. |
| 3 | The boundary is treerig's own code. A hook later added to removal needs its own trust rule. |
| 4 | The store, the commands, verification and the CI tests come first; the gate waits for the first tag. |
| 5 | The pin protects against unreviewed branch code, not against a hostile process of the same user. Branch code that changes `PATH` or sigstore settings (a `.envrc`) is in scope for the cosign run, and a control home it redirects into a checkout is in scope for the gate; a process that can write the control home is not. |
| 6 | `down` and `restore` are out of scope. |
| 7 | `teardown status` and the removal refusal hint at the pin command when the running build is newer than the pin. Nothing updates the pin on its own. |
| 8 | There is one pin per control home. |
| 9 | `--yes` is allowed on `teardown pin`. |
| 10 | The gate fails closed for development builds and for anyone who pinned, not for everyone. A usable pin wins for every build; with no pin, a release build (`semver.IsPublishedRelease`) removes with itself, relocated through `bin/` as before the gate, and a development build refuses unless `--dev-teardown`. This reverses the first design ("fail closed for everyone", which made every user pin, in practice by installing cosign 3 or typing a `--file`/`--sha256` command, before their first removal). The reason is usability with the risk where it is: a release is already the code the user chose to trust (they installed it, from a signed release or a package they chose), and branch code runs in development builds, so the gate that stops it needs to stand there. The accepted limit: a version stamped by any means other than a release tag reads as a release and, with no pin, removes with itself: stamped by hand (`-X …/brand.Version=1.2.3`), by `-ldflags` or `GOFLAGS` from an environment a branch controls (direnv, mise, a devcontainer), or by a build wrapper. This is consistent with decision 5, since a hostile process of the same user could equally replace the binary; the consequence is that the build is trusted as a release, and the mitigation is to pin, because a usable pin overrides it for every build. Nothing in this repository stamps a release-looking version on a non-release build (GoReleaser takes the tag's, a snapshot stamps `0.0.0-dev+<sha>`, Homebrew stamps the tag's, a plain build keeps `0.0.0-dev`), and the rule additionally rejects `+build` metadata, `0.0.0` in any form and `git describe`'s `-N-g<hash>` tail (with or without `-dirty`/`-broken`, or a bare one). |
| 11 | (#210: the hidden `teardown run` is today, step 2a, and so is the gate handing it to a contract-1 pin, built from the parsed options, step 3a; a 0.1.x pin gets `worktree remove <uuid>` from its main worktree, step 3b.) The pinned binary does the whole removal (it resolves, asks, tears down and removes the directory) through a stable hidden `teardown run`, whose arguments the gate builds from the parsed options, never from what the user typed. The contract is numbered and frozen once `remove` is final (#210; "The `teardown run` contract (#210)"). This is owner decision 1 of the 1.0 command line. |
| 12 | (#210: the probe, its refusals and the 0.1.x path are today, steps 3a and 3b.) The gate asks the pin its contract number before the exec, and only a clean, non-matching exit 1 is a 0.1.x release, which gets `worktree remove <uuid>` from the target's main worktree. A pin that answers a contract number above 1 is refused as newer than this treerig; any other answer that is not the clean contract-1 line (that line with an error exit, another exit code, a signal, a crash, a timeout, a failure to start) is refused as not recognised. Neither is ever run through the 0.1.x path. "The probe" has the table. |

**The pin command**, in every message below, is `treerig teardown pin --latest`:
the newest release that is not a pre-release. A development or source build gets
it with the `--file` route beside it (`` `treerig teardown pin --latest` (or
`--file`; see `treerig teardown pin --help`) ``), and a stable release build gets
it alone. The one exception is a pre-release build (`0.1.0-rc.3`: a version
`semver.IsPublishedRelease` accepts that has a pre-release part): `--latest` never
selects a pre-release, so it would pin a different build than the one running, or
refuse, and the message names the build's own version instead
(`treerig teardown pin --release 0.1.0-rc.3`), which runs as written. For a pin
that is broken, the message pins that pin again, not the latest: a release pin by
its own release, a file pin by its own `--file`, `--sha256` and `--release`, which
refuse if the file is no longer the one that was approved. `pinCommandFor`,
`repinCommand` and `noPinRefusal` (`internal/commands/pincommand.go`) are the one
place that makes these commands; the `--latest` refusal in `teardown_release.go`
uses the same `latestRoute` constant. A path or label in a
command is shell-quoted when it needs it (single quotes, `'\''` for an embedded
quote), so a command for a file pin made from `/home/me/sp dir/treerig` still runs.

## Rules

1. **No branch code runs after the gate, for a development build or a pin.**
   `worktree remove` re-executes the pinned binary unless it already is that
   binary, and refuses when the pin is not usable. With no pin, a development
   build refuses, and a release build removes with itself. The invoked build
   parses its flags before the gate, so a flag error or `--help` comes from it;
   neither removes anything.
2. **A pin is installed by an explicit, approved command.** Nothing pins, updates
   or unpins implicitly, and nothing downloads on its own.
3. **Trust is decided once, at pin time.** Afterwards the recorded sha256 is the
   anchor, rechecked at every use, so removal needs no network and no verifier.
4. **The developer escape hatch is a per-invocation flag.** It is never a
   setting, an environment variable or a default.
5. **Ownership is unchanged.** The pinned build proves ownership by labels, as
   every build does; the pin adds a precondition and moves no check.

## Scope and threat model

`worktree remove` runs no project hooks (the hook stages are prepare, seed,
verify, backup and restore), and `treerig.toml` and Compose files are data, so the
code to pin is treerig's own. A hook later added to removal needs its own trust
rule. `down` and `restore` are out of scope.

The pin protects against **unreviewed branch code running as treerig during a
removal**. It does not protect against a hostile process running as the same
user with write access to the control home, which can rewrite the pin as easily
as anything else there. A root-owned location is not a goal.

It does protect against a branch that can choose where treerig looks. A checkout
can set the environment (a `.envrc` setting `TREERIG_CONTROL_HOME`) and can commit
files, so it could commit a `pin.json` and an executable named by its sha256 and
point the control home at them. The gate therefore refuses a control home, or a
`teardown/` directory, inside a git work tree, and requires the pin store to be
owned by the user and not writable by group or others ("How `worktree remove`
uses it"); that is the rule the cosign check applies to cosign, applied to the
pin. The one directory the walk does not look past is the user's home directory
as the user database lists it, handed down by the entry point, and only when it
is the same directory as `$HOME`; it is never derived from the environment, which
a `.envrc` can set. What stays unguarded is a work tree rooted at your real home
directory (dotfiles in `~`).

**Verification trusts the user's `PATH`.** `teardown pin` runs the `cosign` it
finds there, and a fake one can report success. Embedding sigstore-go, which
would remove that dependence, was declined (decision 2). So:

- Run `teardown pin` from a shell you trust, not from a directory whose `.envrc`
  or similar you have not read. Pinning is the user's one deliberate trust act;
  the gate protects the removals after it. Branch code that controls `PATH` at pin
  time could equally replace `treerig` itself, so nothing here claims to defend that.
- treerig narrows the common case: it refuses a cosign that resolves inside a
  checkout or the control home (below), and gives cosign a fixed environment
  (below), so that no `.envrc` can choose its trust root.
- **Accepted limit:** a cosign elsewhere on a hijacked `PATH`, outside every
  checkout and the control home, is trusted.
- **Not supported:** a cosign that is a version-manager shim (asdf, mise). The
  allowlist withholds `HOME`, `ASDF_*` and `MISE_*` on purpose, so such a shim
  cannot run; its version call fails and the refusal says to install a cosign
  binary on `PATH`.

## Where the pin lives

| Item | Path | Version |
| --- | --- | --- |
| Pin file | `<control home>/teardown/pin.json` (`layout.Control.PinPath`) | `"version": 1`, `stateformat.TeardownPin` |
| Pinned teardown binaries | `<control home>/teardown/<binary sha256>` (`layout.Control.TeardownDir`) | none: the name is the version |
| cosign's cache | `<control home>/teardown/cosign/{tuf,tmp}` (`layout.Control.CosignHome`, `CosignTUFRoot`, `CosignTmp`) | none: a derived cache, safe to delete |

One pin per control home, shared by every treerig root that uses it. `teardown/` is
separate from `bin/`: `bin/` holds unvetted copies of whatever was invoked and is
swept by age and count. Directories are `0700` and created by
`files.SecureTeardownDirectory`, which mirrors `SecureBinDirectory`; the pin
file is `0600`, written with `files.AtomicJSON`. Every read and write of the pin
first passes `files.AssertSafeFilePath`. Binaries are stored with
`binstore.Install` (mode `0700`) and `binstore.Hash`/`Path`. The update rules
below are `teardown.Update`, a pure function; `teardown.Save` is the writer
(binary, then `pin.json`, then the sweep) and refuses a pin that does not name
the bytes it installs.

```json
{
  "version": 1,
  "release": "1.2.3",
  "source": "https://github.com/sofired/treerig/releases/download/v1.2.3/",
  "signer": "https://github.com/sofired/treerig/.github/workflows/release.yml@refs/tags/v1.2.3",
  "checksums_sha256": "<sha256 of the verified checksums.txt>",
  "pinned_at": "2026-10-14T12:00:00Z",
  "platforms": {
    "linux_amd64":  { "archive_sha256": "…" },
    "linux_arm64":  { "archive_sha256": "…" },
    "darwin_amd64": { "archive_sha256": "…" },
    "darwin_arm64": { "archive_sha256": "…", "binary_sha256": "…" }
  }
}
```

| Field | Rule |
| --- | --- |
| `release` | A release pin: the version, matching the pattern below and parsing as strict SemVer (`internal/semver`). A file pin: `--release`, `[0-9A-Za-z][0-9A-Za-z._+-]{0,63}`. |
| `source` | The `https://…/releases/download/vX.Y.Z/` base (host required; no user, query or fragment; the `v<release>` path segment must equal `release`, so `vX.Y.Z` or `vX.Y.Z-pre`), or `file:<absolute, cleaned path>`. A `file:` source is what makes it a file pin. |
| `signer` | The cosign identity that was verified: for a release pin, non-empty, with no whitespace and no control characters. Empty for a file pin. |
| `checksums_sha256` | The hash of the verified `checksums.txt`; empty for a file pin. |
| `pinned_at` | RFC 3339, UTC, `Z` suffix. |
| `platforms` | Keyed `<GOOS>_<GOARCH>` of the process that pins and the one that removes (a darwin/amd64 build under Rosetta is `darwin_amd64`). Only four keys exist: `linux_amd64`, `linux_arm64`, `darwin_amd64` and `darwin_arm64`. A release pin has all four; a file pin has exactly one entry, the machine it was made on. At least one entry names a binary. |
| `archive_sha256` | Lowercase 64-hex; empty for a file pin, which has no archive. Recorded for all four platforms of a release pin, from the one verified `checksums.txt`. Kept for platforms not installed here because it records what was signed, lets `status` name the platforms with no binary, and lets a later `pin` for another platform of the same release merge without a new decision. |
| `binary_sha256` | Lowercase 64-hex hash of the extracted `treerig`: the **runtime trust anchor**. `checksums.txt` lists archive digests only, so it is computed at install, after the archive digest matched. Present only for platforms installed on this machine, and omitted rather than written empty: `"binary_sha256": ""` is foreign. Required (and the only digest) in a file pin's entry. |

**Unknown keys are foreign.** Keys are matched exactly (`Release` is not
`release`), and a key may not appear twice in one object. Every key is required
except a platform's `binary_sha256`. None may be `null`. This holds at the top
level and in each platform entry.

A pin carrying a key this build does not know, at a version it reads, is not a
pin this build wrote: a new key is a version bump (`state.md`, "Adding a
migration"), and a security record is not parsed leniently. Version is judged
first, on its own (`state.md`, rule 4).

**Reading.** `teardown.ReadPin` is the one reader, used by `pin`, `status` and
the gate. It returns the pin, no pin, or a refusal:

| Found | Result |
| --- | --- |
| Newer `version` | `stateformat.Newer("use", "the teardown pin <path>", …)`: `state.md`'s refusal, "Upgrade treerig". |
| No version, an unknown version, an unknown key, a duplicate key or a bad field | Foreign: the text below. Never "Upgrade treerig"; never rewritten. |
| `pin.json` is a symlink or not a regular file, or the directory is | `Refusing symlinked or non-file managed path: <path>` (`files.AssertSafeFilePath`). |
| The file cannot be read | `Could not read the teardown pin <path>. Check its permissions, or delete <control home>/teardown/ and pin again.` The system error (`open <path>: permission denied`) follows on the "caused by" line. The gate re-wraps it in its own refusal. |

```
Refusing to use the teardown pin <path>: it is not a pin this build wrote. Delete <control home>/teardown/ and pin again.
```

## Installing or updating the pin

```
treerig teardown pin --release X.Y.Z | --latest   [--yes]
treerig teardown pin --file PATH --sha256 HEX --release LABEL   [--yes]
treerig teardown status [--json]
```

`--release` means "which release" everywhere: with `--file` it is the label the
pin carries, and without it it is the version to download. `--release` and
`--latest` are mutually exclusive, and `--latest` takes no label. `--file`
requires `--sha256` and `--release` and excludes `--latest`; `--sha256` is for
`--file` only; a download takes `--release` or `--latest`. The refusals, in the
order they are checked:

```
--latest cannot be used with --file: a file pin is for a binary you verified yourself.
Missing required flag: --sha256.            (or --release; "Missing required flags: --sha256, --release." for both)
--sha256 can only be used with --file.
--release and --latest cannot be used together.
Missing a source to pin: pass --release X.Y.Z or --latest to download and verify a release, or --file with --sha256 and --release to pin a binary you have verified.
--release must be a version such as 1.2.3 or 0.1.0-rc.1, without a leading v.
```

(The root's own `-V, --version` is the build's own version, so no pin flag
uses that name.) The usage line shows the three forms as `(--release X.Y.Z |
--latest | --file PATH)`, and the description spells out the three forms, because
the full `--file` triple does not fit the 80-column usage line.

There is no `unpin`: deleting `<control home>/teardown/` does it. `--yes` is
"skip the confirmation question", as on `remove`.

### Sources

| Source | Flow |
| --- | --- |
| `--release X.Y.Z` | The value must match release.yml's pattern `^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`. `0.1.0-rc.1` passes, and so does the snapshot's `0.0.0-dev+<sha12>` (a pre-release part and a build part), which is why the CI pin flow runs unchanged against it. Everything is fetched from `https://github.com/sofired/treerig/releases/download/vX.Y.Z/`. |
| `--latest` | **Discovery only.** Fetches `…/releases/latest/download/checksums.txt`, reads the version from the archive names in it (they must all agree and match the pattern), and discards the bytes. Then it behaves as `--release` with that value and refetches everything, `checksums.txt` included, from the versioned URL. `releases/latest` never selects a pre-release, so while a repository has no stable release it answers 404 and the command refuses (below). |
| `--file` | Reads the file once into memory (at most 200 MiB), hashes those bytes, compares with `--sha256`, and `binstore.Install`s the same bytes. For users without cosign and for development. |

```
Refusing to pin the latest release: sofired/treerig has no release that is not a pre-release (or the repository is not reachable). Try `treerig teardown pin --latest` again later, or name a release with `treerig teardown pin --release <a version>`. Releases are listed at https://github.com/sofired/treerig/releases.
```

**What `--file` does, in order.** It checks the flags (all missing required flags are named in one line;
`--sha256` is 64 hex
digits, in either case, compared in lowercase; `--release` fits the label
pattern; this platform is one of the four), reads the file once, hashes those
bytes and compares, checks that they are an executable for this platform, reads the pin (a newer or foreign one refuses here),
shows the plan, asks, reads the pin again, and calls `teardown.Update` and
`teardown.Save` with the bytes it hashed. The second read is the
read-modify-write's: the plan was drawn from a read a prompt old, and nothing
locks the pin, so a pin that became newer or foreign while the prompt was up is
refused rather than overwritten; a writer landing after that read still loses to
this one (last writer wins). The plan shows the full digest, not an elided one.
A relative `--file` is resolved against the working directory the entry point
gave, and the source is the absolute, cleaned result. A mismatch refuses before
anything is asked or written:

```
Refusing to pin <release>: <path> has sha256 <found>, not the <given> you supplied. Nothing was pinned. Check that you are pinning the file you verified and that --sha256 is its digest.
```

A digest that matches is the approval, but it does not make any file a pin. After the
comparison, `teardown.CheckExecutable` reads only the headers (`debug/elf` for
`linux_*`, `debug/macho` for `darwin_*`) and refuses an empty file, a file of
another format or one built for another architecture (a fat Mach-O passes when it
holds this one), so `status` cannot report such a file as intact:

```
Refusing to pin <release>: <path> is not a <platform> executable (<reason>). Nothing was pinned. Pin the treerig binary built for this machine.
```

On success, one line on stderr and nothing on stdout:
`Pinned the teardown binary: release <release> (<platform>), stored at <path>.`
(the path is named by the hash); a sweep that could not finish is a warning after it.

`--file --sha256` is also the **offline route**: a user who verified a download
by hand with the steps in `docs/install.md` ("Verifying a download"), or has no network, pins without cosign.

### Download bounds

- HTTPS only, for the base URL and every redirect; a redirect to another scheme
  is refused. One command's downloads share a 10-minute timeout.
- Size caps: `checksums.txt` and the bundle 1 MiB each, the archive 100 MiB.
- Extraction reads the gzip stream through a 500 MiB bound and accepts exactly
  one regular entry named `treerig` or `./treerig`, of at most 200 MiB. Other
  regular entries (including `completions/treerig`) and directories are skipped
  and never written. A link entry of any kind, an absolute name, a name with
  `..`, a duplicate `treerig` or a missing one refuses the archive.
- The fetcher is an interface (`releasefetch.Fetcher`) whose one implementation
  wraps an `*http.Client`; `commands.Env.Releases` carries it. `cli.MainProcess`
  builds the client, with `Proxy: http.ProxyFromEnvironment` set explicitly and a
  `CheckRedirect` that refuses non-HTTPS (the fetcher also refuses a non-HTTPS
  redirect through a client that would follow one, and asks for the identity
  encoding so `net/http` does not decompress a body behind the size cap).
  `cli.Main` passes none, so a download from an in-process test refuses (`this
  process has no way to download a release`) rather than reaching the network. That is a deliberate exception to
  "values come from `getenv`": `net/http` reads the proxy variables itself, and
  `MainProcess` is the entry point, where environment reads belong. Library code
  never reads them.

### Verification

Before the pin is written to the control home. (The one thing written there
earlier is cosign's own cache, `teardown/cosign/`, below: derived, not stored
state.)

1. `checksums.txt` and `checksums.txt.sigstore.json` are written to a `0700`
   temporary directory under `teardown/cosign/tmp/`, chosen by treerig and never by
   `TMPDIR`, and the bytes held in memory are the ones parsed later; the file
   cosign verified is read back and must equal them. Each fetch is announced on
   stderr (`Downloading <url>…`), since a stalled body otherwise waits out the
   timeout in silence.
2. cosign is resolved **once** with `run.ResolveExecutable`, and that
   **PATH-resolved path**, made absolute (a relative `PATH` entry against the
   working directory the entry point gave, never the process's own), is the one run for
   both steps below, so a `PATH` change between them cannot swap it. It is run as
   resolved, not as its canonical form, because a multi-call binary or wrapper
   script dispatches on `argv[0]`. For the containment test only,
   it is then canonicalised with `filepath.EvalSymlinks`, and **refused** when
   that result is inside one of the roots below. The plan shows both paths and
   the version, as in `cosign /usr/local/bin/cosign -> /opt/cosign/cosign (3.0.6)`.
   The gap between the check and the exec is accepted, as in the TOCTOU row. A
   cosign that is a symlink can be repointed inside that gap by a process that
   can write the link's directory; that is the same accepted limit as a cosign
   on a hijacked `PATH`.
3. `<cosign> version --json` is parsed and its `gitVersion` read (a leading `v`
   dropped). **3.0.0 or newer** is required, because the release workflow
   installs cosign v3.0.6 (`release.md`) and writes the protobuf bundle that
   cosign 3 reads. `devel`, a pre-release of 3.0.0, an unparsable value or
   missing output refuses.
4. `<cosign> verify-blob` runs with this argv and nothing else:

   ```
   <cosign> verify-blob
     --bundle <tmp>/checksums.txt.sigstore.json
     --certificate-identity https://github.com/sofired/treerig/.github/workflows/release.yml@refs/tags/vX.Y.Z
     --certificate-oidc-issuer https://token.actions.githubusercontent.com
     <tmp>/checksums.txt
   ```

   The identity is an exact string, not a regular expression, and carries the
   version being pinned, so another tag's signature does not verify.
5. Only now is `checksums.txt` parsed: exactly one line `<64-hex>  <archive
   name>` for the exact archive name, else refuse. The archive's sha256 must
   equal it.
6. The archive is extracted as above; the `treerig` bytes are hashed, giving
   `binary_sha256`.

For `--file` only the supplied digest is checked; the plan says so. There is no
sha256-only download mode (a digest fetched from the file's own source proves
nothing), and no flag skips the signature or changes the identity.

**Containment roots** (no `git` is run):

| Root | Source |
| --- | --- |
| The control home | `canonical(controlHome)`. **Required.** |
| The current checkout | Walk up from the working directory to the first ancestor holding a `.git` file or directory. **Required** when there is one: a `.git` that cannot be read or followed refuses. |
| That checkout's repository | For a worktree, follow the `.git` file's `gitdir:` to the git directory and its `commondir`, and take the parent when the common directory is named `.git`, else the directory itself; named "the repository of this checkout". With no `commondir` (a submodule) there is no repository root and none is guessed. |
| The repository's listed worktrees | Each `<common dir>/worktrees/*/gitdir` file holds the path of a linked worktree's `.git` file; its directory is a root ("a worktree of this repository"). This covers worktrees treerig never registered, such as worktrees outside the repository, siblings of its checkout. No `git` is run; at most 1000 entries. |
| Registered worktrees | The registry's records, each placed by the root its index card last recorded (a registration carries no path of its own, and `git` is not run to find one). Empty or absent: no roots; a record with no card contributes none, so a worktree that never ran `up` and is neither the checkout nor listed is not checked. Unreadable or of a newer format: skipped with a note on stderr, not a refusal, since pinning is the bootstrap. |

Discovery fails closed: a required root that cannot be resolved refuses the pin
(`Refusing to pin <release>: could not work out where cosign must not live: …`).
A listed or registered worktree whose card or `gitdir` file cannot be read is
skipped, counted, and reported once (`N worktrees could not be checked for
cosign (an index card, a gitdir file or the worktree list could not be read).`).
A worktree list that exists but cannot be read counts as one; only an absent
list means "no listed worktrees". Unreadable registry records are reported
once, with their count.

Each root is canonicalised with `registry.CanonicalPath`, which tolerates a path
that does not exist yet. Containment compares canonical forms with `filepath.Rel` and rejects a result
that is `..` or starts with `..` plus a separator; a string prefix is never used,
so `treerig.foo` is not inside `treerig`. Each ancestor of the cosign path is also
compared with each root through `os.SameFile`, on every platform (one stat per
ancestor), which sees through the case-insensitive volumes of macOS.

**The cosign contract.**

- The policy (the argv) is a small interface with one production implementation,
  keyless with the identity above; tests supply their own.
- cosign runs through `run.Runner` under a context timeout (10 seconds for
  `version`, 60 for `verify-blob`).
- Its environment is an **allowlist**, not treerig's own with some variables
  removed. cosign binds every flag to a `COSIGN_<FLAG>` variable
  (`COSIGN_TRUSTED_ROOT` picks the trust root, `COSIGN_INSECURE_IGNORE_TLOG=true`
  turns the log check off), reads `SIGSTORE_*`, and finds its TUF cache from
  `HOME`, so a denylist cannot be made complete against what a checkout's
  `.envrc` can set. (A `.envrc` can set variables but cannot write the control
  home, which is why the same reasoning does not apply to the pin.) cosign gets
  `PATH` (relative entries made absolute), `LANG` and `LC_*`, `HTTP_PROXY`,
  `HTTPS_PROXY` and `NO_PROXY` in both cases, `SSL_CERT_FILE` and `SSL_CERT_DIR`,
  and three that treerig sets itself: `HOME=<control home>/teardown/cosign`,
  `TUF_ROOT=<control home>/teardown/cosign/tuf` and
  `TMPDIR=<control home>/teardown/cosign/tmp`, all `0700` and checked like the
  other managed directories. `ALL_PROXY` is not passed. Checked against cosign
  v3.0.6: with only these, `TUF_ROOT` relocates the cache, the first run fetches
  it from `tuf-repo-cdn.sigstore.dev`, and the cache persists across runs. The
  directory is a cache: derived, unversioned, safe to delete, never touched by
  the sweep (which reads only regular files) or by `status`.
- The same reasoning gives the pinned child its environment: the removal gate
  drops `LD_*`, `DYLD_*`, `GODEBUG` and `GOFLAGS` before it execs the pinned
  binary ("How `worktree remove` uses it"). cosign's environment is an allowlist
  because a denylist cannot be made complete against what a `.envrc` can set for
  a program with a flag-per-variable convention; the pinned child's is a denylist
  of exactly the variables that act before a Go program's first line, since the
  child is treerig itself and its other variables (`TREERIG_HOME`, `DOCKER_HOST`,
  `PATH`) are the removal's own inputs.
- Its stderr, through `text.Printable` and cut to about 2 KiB, is part of every
  refusal:

```
Refusing to pin <release>: cosign resolves to <path> [(<canonical path>, only when it differs)], which is inside <the worktree <slug> | this checkout | the repository of this checkout | a worktree of this repository | the control home>, where branch code could have put it. Install cosign outside any checkout, or verify the download by hand and use `treerig teardown pin --file PATH --sha256 HEX --release LABEL`. Nothing was pinned.
Refusing to pin <release>: cosign 3.0.0 or newer is required to verify it, and cosign is not on PATH | <path> does not qualify (<found>) | no usable cosign was found (<found>). Install cosign | Upgrade cosign, or verify the download by hand and use `treerig teardown pin --file PATH --sha256 HEX --release LABEL`. Nothing was pinned.
```

A failed `verify-blob` is classified from cosign's exit and its `Error:` lines
(a `WARNING:` about the trust root can precede a real signature failure), in this
order of precedence, and only what the class supports is advised:

| Class | Refusal |
| --- | --- |
| Signature or identity (`none of the expected identities matched`, `invalid signature`, `failed to verify log inclusion`, …) | `` Refusing to pin <release>: checksums.txt did not verify against the release workflow's signature. cosign said: "<stderr>". Do not trust this release. Nothing was pinned. `` The `--file` form is never offered. |
| Trust root not loaded (`trusted root is required`, TUF errors) | `` Refusing to pin <release>: cosign could not load the Sigstore trust root. cosign said: "<stderr>". Run `cosign initialize` once with network access, or verify the download by hand and use `treerig teardown pin --file PATH --sha256 HEX --release LABEL`. Nothing was pinned. `` The only class that offers the file form. |
| cosign could not be started | `` … cosign could not be run (<reason>). If it cannot load its trust root, run `cosign initialize` once with network access, then run this again. Nothing was pinned. `` |
| Timeout (60 seconds) | `` … cosign did not finish within 60 seconds. If it is fetching its trust root on a slow connection, run `cosign initialize` … `` |
| Anything else | `` Refusing to pin <release>: cosign could not verify checksums.txt. cosign said: "<stderr>". Nothing was pinned. `` No advice. |

A cancellation or the download deadline ending while cosign runs is returned as
that, never as a cosign refusal. Network failures end `Nothing was pinned. Check
your network connection and HTTPS_PROXY settings, then run it again.`, and a
timeout reads `10 minutes`.

### Versions

`internal/semver` is a small hand-written comparer, not
`golang.org/x/mod/semver`, which would be a new dependency in `go.mod`.

- **Parsing is strict SemVer 2.0.** `major.minor.patch` with no leading zeros, an
  optional `-` pre-release and an optional `+` build, each a dot-separated list of
  `[0-9A-Za-z-]` identifiers that are never empty; a numeric pre-release
  identifier has no leading zero. `01.2.3`, `1.2.3-01`, `1.2.3-a..b` and
  `1.2.3-+` are rejected.
- **Precedence is section 11.** Build metadata is ignored. A pre-release ranks
  below its release. Identifiers compare left to right: numeric below
  alphanumeric, numeric by value, alphanumeric as ASCII strings, and a shorter
  list ranks below a longer one when the shared identifiers are equal. Numeric
  values are compared as big integers (digit count, then lexically), so no width
  overflows.
- **Failure is conservative.** A version that does not parse, and a development
  version (`0.0.0-dev…`), are never newer than anything, and a `gitVersion` that
  does not parse fails the cosign minimum.
- **The table test** uses section 11's ordering (`1.0.0-alpha < 1.0.0-alpha.1 <
  1.0.0-alpha.beta < 1.0.0-beta < 1.0.0-beta.2 < 1.0.0-beta.11 < 1.0.0-rc.1 <
  1.0.0`) and the rejected strings above.

### Updating an existing pin

| Existing pin | Result |
| --- | --- |
| None | Written. |
| Same `checksums_sha256` (the same release, another platform) | Merged, in this order: (1) a platform only the new pin names is added; (2) a platform both name takes the new `binary_sha256`, and keeps the existing one when the new pin recorded none; (3) platforms the new pin omits, and the existing `release`, `source` and `signer`, are kept; (4) `pinned_at` is refreshed. Two pins with one `checksums_sha256` cannot differ in a platform's `archive_sha256` (one verified `checksums.txt` lists one), so that case is unreachable; the code replaces such an entry whole, and the writer refuses a result that names no binary. |
| Any other release or source | Replaced. A file pin has an empty `checksums_sha256`, so it never merges. |
| Older or newer release than the new pin | Allowed, including a downgrade; the plan names it: `(current pin: 1.3.0; this is older)`. File labels are not compared. |
| Newer format | `pin` refuses with `state.md`'s refusal. |
| Foreign | `pin` refuses with the foreign text above, which says to delete `<control home>/teardown/`. |

### Approval

`pin` reuses `confirm` (prompt.go): the plan on stderr, then `Pin this build for
worktree removal? [y/N]`; only `y` or `yes` followed by Enter pins. Without a
terminal it refuses with `Cannot ask for confirmation without a terminal. Pass
--yes to pin this build for worktree removal.`, and with `CI` set it refuses
with `Cannot ask for confirmation: CI is set. Pass --yes to ...`; any other
answer gives `Cancelled; nothing changed.` and exit 1.
`--yes` skips the question and still prints the plan. Values from the network or
the file system go through `text.Printable`.

A release pin's plan:

```
Pin the teardown binary
  release   1.2.3  (current pin: 1.1.0)
  source    https://github.com/sofired/treerig/releases/download/v1.2.3/
  signer    https://github.com/sofired/treerig/.github/workflows/release.yml@refs/tags/v1.2.3  (cosign verified)
  cosign    /usr/local/bin/cosign -> /opt/cosign/cosign  (3.0.6)
  platform  linux_amd64  sha256 3f2a…
  `worktree remove` does not run this binary yet.
```

A `--file` pin's plan, where no signature is checked and cosign is not run:

```
Pin the teardown binary
  release   my-build  (current pin: none)
  source    file:/home/me/treerig
  signer    none (digest supplied by you); no signature was checked
  platform  linux_amd64  sha256 3f2a…
  `worktree remove` does not run this binary yet.
```

### Writing, concurrency and the sweep

No lock exists for the pin, so the lock order is unchanged. A writer:

1. `binstore.Install`s the binary (atomic, idempotent, refreshes the mtime of a
   reused one);
2. replaces `pin.json` by atomic rename; the last writer wins, and a reader sees
   the old pin or the new one, never a mixture;
3. checks that the binary is still there and installs it again if it is not;
4. drops the name of any merged-in binary whose file is gone, rewriting
   `pin.json` if it did;
5. then, best-effort and after the last pin write, runs the **teardown sweep**.

`teardown.Save` is this sequence, and `teardown.Update` is the pure merge step
before it. A concurrent merge is a read-modify-write with no lock, so two
writers pinning other platforms of one release at once can lose one platform's
entry (the last writer wins). `teardown status` reports the platform with no
binary, and pinning again on the machine for that platform repairs it.

**The sweep's rules.** It reads `teardown/` with `Lstat` and considers only
regular files, never a symlink, a directory, `pin.json` or anything else.

- It removes a stored binary, named 64 lowercase hex characters, that no pin
  names.
- It removes a temporary file a killed writer left, named by
  `files.AtomicWrite`'s own format: `<64 hex>.tmp.<pid>.<suffix>` or
  `pin.json.tmp.<pid>.<suffix>`
  (`^([0-9a-f]{64}|pin\.json)\.tmp\.[0-9]+\.[0-9a-z]+$`). Without this they
  would stay until `teardown/` is deleted.
- It reads the pin on disk once, before removing anything, and keeps every
  `binary_sha256` that pin names as well as those of the pin it was given. If
  that read fails for any reason but the file being absent (an I/O error, a
  foreign or newer pin, an unsafe path), it removes nothing. So while the pin
  is foreign or newer every sweep is skipped, and temporary files from killed
  writers stay until the pin is fixed.
- It keeps any file modified within the last 10 minutes.
- It looks at each file again just before removing it, and skips one that is no
  longer a regular file or has become fresh.

The grace window protects a binary installed in the last 10 minutes: a
concurrent writer's fresh install that its own `pin.json` rename has not reached
yet, and the temporary file of a write in progress. The remaining window is a
writer stalled for more than 10 minutes between its install and its rename, or a
rename that lands between the sweep's read of the pin and its unlink: the new
pin then names a binary that is not there. That costs a refusal and a re-pin,
never a wrong binary run, because the gate checks the binary's hash at every
use.

The sweep never runs from the gate or from `status`. `binstore.Prune` is not
used: it ranks every entry of a directory by age and count under `bin/`'s policy
and has no notion of a pin file or of which entries a record names. `Save`'s
errors are internal and lowercase; the commands wrap them.

### `status`

Says what `worktree remove` would do on this machine, and ends the report with the
one line that says it. Stdout carries the report; exit 0 means removal would run:
the pin is intact and its store acceptable to the gate, or there is no pin and this
is a release build, which needs none. Anything else is a refusal on stderr with
exit 1: a development build with no pin, a pin that cannot be used, or an intact
pin whose store the gate would refuse (a control home inside a git work tree, a
store others can write, or a noexec mount), the last as a warning first, with the
gate's own words, in the text form and with `--json` alike (stdout stays the report
or the document). The closing line says `remove: would refuse (see the
warning below)` for that last case, and a plain `would refuse` for the others, whose
problem line below it is the error.

| State | Stdout | Exit |
| --- | --- | --- |
| Intact, and the store acceptable to the gate | `Teardown pin: release 1.2.3 (linux_amd64)`, then `source`, `signer` (`none (digest supplied by you)` for a file pin), `binary <path> sha256 <hash> ok`, `pinned <time>`, `attestation not checked` for a release pin, and the unindented line `remove: will run this binary` | 0 |
| No pin, a development build | the line `remove: would refuse` | 1 |
| No pin, a release build | the line `remove: will run this build (a release; no pin needed)`; stderr says none is needed and how to pin | 0 |
| Newer or foreign | nothing | 1 |
| Intact, but the store is one the gate would refuse | the report, ending `remove: would refuse (see the warning below)` | 1 |
| No binary for this platform, or the binary missing or different | the report, with `missing` or `sha256 <found>, pinned <want>`, and the line `remove: would refuse` | 1 |

The problem lines on stderr:

```
No teardown binary is pinned. Pin one with <pin command>.            (a development build)
No teardown binary is pinned, and a release build needs none. Pin one with <pin command> to make removal run a verified, pinned build.   (info, a release build)
The teardown pin has no binary for <platform>. Pin one on this machine with <pin command>.
The pinned teardown binary <path> <problem>. Pin it again with <pin command>.
```

`--json` prints one document on stdout and the same exit code:
`{"pinned", "ok", "removal", "release", "source", "signer", "pinnedAt",
"platform", "binary": {"path", "sha256", "state"}, "running": {"version", "isPin",
"newerThanPin"}}`, where `state` is `ok`, `missing`, `mismatch` or `none`, and
`removal` is what `worktree remove` would do: `"pin"` (it would run the stored
binary), `"this-build"` (no pin, and this is a release build, which needs none) or
`"refuse"`. `removal` is present in every case, as an additive field, and
`"refuse"` is exactly the exit-1 cases that print a document. With no pin it prints
`{"pinned": false, "removal": …}`: `"this-build"` and exit 0 for a release build,
`"refuse"` and exit 1 for a development build. The exit code is 0 exactly when
`removal` is `"pin"` or `"this-build"`; a pin that is intact but whose store the gate
would refuse is `"refuse"` with its warning on stderr and exit 1. The `worktree
remove:` line is part of the text form only.

Details the table leaves open:

- With `--json`, the problem line still goes to stderr and the exit code is the
  same; the document is printed first. A newer or foreign pin prints no document
  (the pin cannot be described), only the refusal.
- Keys are camelCase and optional keys are omitted, as for every other
  document (`docs/json-output.md`): `signer` is absent for a file
  pin, and `binary.path` and `binary.sha256` are absent when `state` is `none`.
  A newer or foreign pin prints nothing on stdout, and `docs/json-output.md` says that empty
  stdout with exit 1 means the pin could not be read.
- `binary.sha256` is the digest the pin records for this platform, and `state`
  says whether the file at `binary.path` has it; the digest found on disk is in
  the text form only. The state set stays closed: `mismatch` also covers a
  stored path that cannot be read, or is not a regular file (a symlink
  included), because the gate refuses all of them alike; the text form's
  problem line says which. `teardown.InspectBinary` makes the check, opening the
  file with `O_NOFOLLOW` and hashing the descriptor it opened; the gate makes the
  same check with `teardown.OpenBinary`, which keeps that descriptor to execute.
- `platform` is this machine's key. `running.isPin` is true when the running binary's bytes hash
  to this platform's `binary_sha256`, which only the real entry point can tell
  (`Env.Executable`), so it is false under `cli.Main`.
- The hint is printed in every state in which a pin was read, after the report
  and before the refusal, and only in the text form: `--json` carries
  `newerThanPin` instead. A file pin never drives it (`newerThanPin` is false):
  its release is a free label, so a file pin labelled `1.0.0` is not a claim
  about a version.

When the running build's version is newer than the pin's release (by the
comparer above), the human form adds on stderr:

```
The running build (<version>) is newer than the pinned release (<release>). Pin the new build with <pin command> to update it.
```

**`doctor`** looks at the same things without executing anything
(`teardownPinChecks`, with `teardown.OpenBinary` and the gate's `newerHint`):
`registry.teardown-pin` is ok when the pin and its binary are intact, and also when
nothing is pinned and the running build is a release (removal needs none), a
warning when nothing is pinned and the build is a development build (removal
will refuse, but nothing is broken yet), the pin has no binary for this
platform or the running build is newer than it, and a failure
when the pin cannot be read, is newer or foreign, or its binary is missing or
different. `registry.teardown-store` adds a failure for a control home inside a
git work tree (`location`) or a store that is not private to the user
(`ownership`), and a warning for a noexec mount (`noexec`), only when a pin exists.

## How `worktree remove` uses it

A release build is decided by one function, `semver.IsPublishedRelease`: a release
version (the strict pattern of "Sources", pre-release suffixes such as `-rc.2`
included), with no `+build` metadata, not `0.0.0` in any form, and not ending in
the `-N-g<hash>` that `git describe` appends (with or without `-dirty` or
`-broken`, or a bare `-dirty`/`-broken`). Everything else is a development
build. Release builds take their version from the tag (GoReleaser's
`-X …/brand.Version={{ .Version }}`, Homebrew's `#{version}`); a snapshot stamps
`0.0.0-dev+<sha12>` and a plain build keeps `0.0.0-dev`. `docs/install.md` tells
source builders they may stamp their own version; one that looks like a release is
treated as one, which decision 10 accepts.

The gate is the first act of `worktree remove`, before `Context` is built and
before any lock is taken. A lock's descriptor is close-on-exec and would not
survive the exec, and nothing has been mutated yet. It is not in
`RemoveWithContext`. `Env.Executable` and `Env.Exec` are the seams: nil from
`cli.Main` and from hand-built test Envs, which skips the gate, and wired only by
`cli.MainProcess`, which is where the gate fails closed (for a development build
without a pin or the flag, and for any pin that is broken;
`TestEnvBuilderRelocationWiring` pins the wiring). The gate is
`teardownGate` in `internal/commands/teardown_gate.go`; it is a function of `Env`,
so it lives with the commands, and `internal/teardown` holds what it needs to
verify and run a file (`OpenBinary`, `Binary.ExecPath`).

The checks run in this order; every path comparison uses
`canonical(controlHome)`, symlinks resolved on both sides:

```
Gate(env, options):
  controlHome := canonical(checkedHome(env.Getenv))        -- failure: refuse
  running := canonical(executable)                         -- fails: refuse, unless --dev-teardown
  if running is named like a stored binary (64-hex) in teardown/ or bin/ (os.SameFile):
      bytes := the running file's hash                     -- unreadable: refuse, unless --dev-teardown

  1. running is <controlHome>/teardown/<64-hex> and bytes == that name:   -- a pinned child
       if options.DevTeardown: refuse
       pin := ReadPin()                              -- absent, unreadable, newer, foreign: refuse
       platforms[GOOS_GOARCH].binary_sha256 != name: refuse
       print the child line; return
  2. running is <controlHome>/bin/<64-hex>, bytes == that name, options.DevTeardown:
       return                                         -- the relocated dev copy: silent
  3. options.DevTeardown:  warn; relocate through bin/; return   -- any build, pin or none
  4. pin := ReadPin()                                 -- foreign, newer, unreadable: refuse
     if there is no pin:
       a release build (semver.IsPublishedRelease):  relocate through bin/; return
       a development build:                          refuse
     refuse if the running build cannot be identified (it might be the pinned child)
     refuse if the control home or teardown/ is inside a git work tree
     entry := pin.platforms[GOOS_GOARCH]              -- absent or no binary_sha256: refuse
     stored := teardown/<entry.binary_sha256>
     the stored file must hash to entry.binary_sha256 -- else refuse
     refuse unless the control home, teardown/, pin.json and the stored file
       are owned by the euid and not group- or other-writable
     refuse on empty Args; refuse if the context is already cancelled
     print the parent notice; exec stored, through the descriptor that was
     hashed, with the same argv and the environment minus LD_*, DYLD_*,
     GODEBUG and GOFLAGS                              -- error, or a nil return: refuse
```

- **Check 1 is a pinned child.** It reads the pin only to confirm membership: the
  entry for this `GOOS_GOARCH` must name the child's own hash. A stale file left
  in `teardown/` by a failed sweep or a manual copy does not run once the
  pin does not name it, and a pin replaced in the milliseconds between the exec
  and this check makes the child refuse safely (nothing is removed; run the
  command again). It requires a readable pin whose entry for this platform names
  it: an absent, unreadable, newer or foreign pin, or one that does not name it,
  all refuse, so running `teardown/<hash>` directly is no way around the pin (the
  `--dev-teardown` path is the only intended exception).
  The child line is printed only when it proceeds. A pinned child that finds no
  pin at all refuses with the same text as one the pin does not name (its row
  below): there is nothing to say to it about `--dev-teardown`, which it refuses.
  A child does not repeat check 4's location and ownership tests: it is already
  running, and it is only confirming that the pin names it.
- **Check 2 is how `--dev-teardown` avoids a second notice.** Relocation
  re-executes the same argv from `bin/<hash>`, so the flag travels with it and no
  environment marker exists. A `bin/` copy run without the flag matches neither
  check 1 nor 2 and goes to check 4: a relocated copy is never trusted as the pin.
  Running a `bin/<hash>` copy by hand with `--dev-teardown` prints no notice; the
  user has chosen it twice.
- **Detection is by path and bytes, and hashes only what the name earns.** The
  running binary is read and hashed only when its name is 64 hex digits and its
  directory is the teardown or bin directory (compared with `os.SameFile`, not as
  text), so an ordinary build costs no read. A build that cannot find its own
  path (`os.Executable` fails), or cannot read a file named like a stored binary,
  refuses unless `--dev-teardown` was given: a pinned child that did not
  recognise itself would exec the stored binary again, forever. Only the dev path
  survives that; the warning then says `sha256 unknown` and the removal goes on,
  with relocation reporting whatever it cannot do. A running binary whose bytes
  equal the pin, such as a package-managed `/usr/bin/treerig`, still re-executes
  the stored copy, whose location and permissions treerig controls.
- **The pin store must be one a branch could not have written** (check 4). A
  branch can commit a `pin.json` and an executable named by its sha256, and an
  environment file (`.envrc`) that sets `TREERIG_CONTROL_HOME` to them; the pin
  would verify and the gate would run branch code with no `--dev-teardown`. That
  is the cosign containment rule ("Verification") applied to the pin store. The
  gate canonicalises the control home and `teardown/` and walks each upward for an
  entry named `.git` (a file or a directory, as for a linked worktree); either
  inside a work tree refuses. No `git` is run.

  **The one exemption, and where it comes from.** The walk stops before a
  directory that is the same file (`os.SameFile` on the canonical paths, so
  another spelling or a case-insensitive volume does not matter) as the user's
  home directory, so a dotfiles repository whose work tree is `~` does not
  condemn `~/.treerig`. That home is never `$HOME`: a checkout's `.envrc` can set
  `HOME=$PWD` and `TREERIG_CONTROL_HOME=$PWD/.c`, which would move the boundary
  above the checkout's own `.git` and let a planted pin pass. It is the home
  directory the user database lists for the effective user, looked up by
  `cli.MainProcess` (`os/user.LookupId`, not `Current`) and carried in
  `Env.PasswdHome`. The exemption applies only when that directory exists and is
  the same file as the checked `$HOME`; an empty answer, a failed lookup, or a
  database home that disagrees with `$HOME` exempts nothing, and the dotfiles
  user then gets the location refusal (fix: put the control home outside any
  work tree, which a home with no `.git` above `~/.treerig` always is).
  `os/user.Current` is avoided on purpose. Without cgo on Linux (what a release
  build is, `CGO_ENABLED=0`) it falls back to `$HOME` and `$USER` when
  `/etc/passwd` has no entry for the user, so it can return the environment's
  answer; `LookupId` reads `/etc/passwd` only (no NSS, LDAP or sssd without cgo)
  and fails instead of guessing. On macOS, with or without cgo, both go through
  `getpwuid_r` in libc, so Directory Services users resolve, and neither falls
  back to `$HOME`. The residual risk is a work tree rooted at your real home
  directory, which the exemption leaves unguarded. It then requires the control home, `teardown/`, `pin.json` and the
  stored binary (by `fstat` of the descriptor that will run) to be owned by the
  effective user, with no group or other write bit. `teardown status` and `doctor`
  report both, without running anything.
- **Verify and execute are one act.** `teardown.OpenBinary` opens the stored file
  with `O_NOFOLLOW` and `O_NONBLOCK` (a FIFO swapped in at the path then fails the
  regular-file test instead of hanging the open), requires a regular file and
  hashes the descriptor it opened. On Linux the gate then hands `execve` the
  descriptor's own `/proc/self/fd/<n>` path, which the kernel resolves to that
  open file, so a rename or replacement of `teardown/<hash>` after the hash cannot
  change what runs (the descriptor is close-on-exec, which is fine for an ELF
  binary). macOS has no `fexecve`, so there `ExecPath` can only re-check,
  immediately before the exec, that the path still names the file that was hashed
  (`os.SameFile`) and refuse if it does not; see the TOCTOU row under
  "Platforms". Either way the program keeps the caller's `argv[0]`.
- **Before the exec.** An empty `Args` (a process with nothing to pass on) refuses.
  The context is checked and, if a signal has cancelled it, the cause is returned
  and the process dies by that signal: an exec resets handlers, so the new image
  would forget the interruption and remove anyway. A signal that lands after that
  check and before `execve` is not seen by this process; the pinned binary starts
  with default handlers and installs its own at start, so the window is the few
  instructions between the check and the system call, and what it can cost is a
  removal that was not interrupted. Nothing has been mutated yet.
- **After the exec call.** `Env.Exec` returns only on failure. A fake that returns
  nil is refused too ("the exec call returned without starting it"), since
  nothing may go on in this process unpinned.
- **Who speaks.** The parent prints its notice before the exec; the child prints
  its line after it and then runs `RemoveWithContext`, so the child also asks the
  confirmation (`confirm` lives in `RemoveWithContext`, remove.go).
- **It fails closed where it applies.** A development build without a pin or the
  flag refuses, a release build with no pin removes with itself, and every failure
  of a pin that exists refuses, whatever the build. A refusal is exit 1 as an
  expected failure (`clierr`), prints nothing on stdout and removes nothing.
- **Ordering with no pin.** The pin is read before the location and ownership
  checks, so with no pin they are never reached: there is no pin for a branch to
  have planted, and a release build does what it did before #146 (#7's
  relocation). `teardown status` and `doctor` report accordingly: no pin on a
  release build is fine, and `registry.teardown-store` appears only once a pin
  exists.
- **Arguments and environment.** The arguments are built, never passed
  through: `teardown run` for a pin that answers contract 1 ("The child's argv"),
  `worktree remove <uuid>` for a 0.1.x pin ("The 0.1.x fallback"). The
  environment passes through with one filter: `LD_*`, `DYLD_*`, `GODEBUG` and
  `GOFLAGS` are dropped, because they change what a program loads or how its Go
  runtime behaves before its first line runs, and a `.envrc` could set them to
  put branch code into the pinned binary. The gate filters the environment it was
  given (`Env.Environ`); it does not read the process's own, which stays the entry
  point's job. Control-home resolution reads the same variables as every other
  command, through `env.Getenv`; the gate sets and reads no others. The pinned
  release parses the flags: one added later is rejected by it as unknown, and the
  remedy is to update the pin.
- **Exit codes** after a successful exec are the pinned build's.
- **`bin/` serves only `--dev-teardown`.** The pinned path never writes to it,
  since it would copy the very code the pin exists to avoid.

**The two lines** (stderr, through `env.Logger`, values via `text.Printable`):

```
Running the pinned teardown binary <path> (release <release>) to remove <target>.
Running as the pinned teardown binary (version <version>).
```

Both lines are intended: the parent's says what it is about to run, and the
child's proves that it ran, with `brand.Version`. When the running build is newer
than the pin, the parent's line ends with the hint sentence from `status` (a file
pin never adds it), so a stale pin is seen on the run that works. The "pinned code
ran" test builds the pinned binary with
`-X github.com/sofired/treerig/internal/brand.Version=pinned-test`, pins it,
invokes a differently versioned build, and asserts the second line, which only
the pinned binary can print.

**Refusals** share one template, `Refusing to remove <target>: <reason>. <next
step> Nothing was removed.`, where `<target>` is `the worktree <identifier>` or
`this worktree`:

```
Refusing to remove <target>: this is a development build (<version>), which may carry a branch's code, and no teardown binary is pinned. A development build removes only with a pinned one (a release build needs none).
  Pin the latest release: `<name> teardown pin --latest`
  or a treerig you trust: `<name> teardown pin --file <a treerig you trust> --sha256 <its sha256> --release <a label>`
  (`<name> teardown pin --help` explains both). To remove with this build's own code while you work on removal itself, add `--dev-teardown`. Nothing was removed.
Refusing to remove <target>: the pinned teardown binary <path> cannot be read (<error>) / has sha256 <found>, not the pinned <want>. Pin it again with <re-pin command>. Nothing was removed.
Refusing to remove <target>: the teardown pin has no binary for <platform>. Pin one for this machine with <re-pin command>. Nothing was removed.
Refusing to remove <target>: the teardown pin <path> is not one this build wrote. Delete <control home>/teardown/, then pin again with <pin command>. Nothing was removed.
Refusing to remove <target>: the teardown pin <path> could not be read (<error>). Check its permissions, or delete <control home>/teardown/ and pin again with <pin command>. Nothing was removed.
Refusing to remove <target>: this teardown binary <path> is not the one the pin names, or the pin was replaced just now. Run this again; if it refuses again, pin it again with <re-pin command>. Nothing was removed.
Refusing to remove <target>: <path>/ is inside the git work tree <root>/, where a branch could plant its own teardown pin. Keep the control home outside every checkout: move TREERIG_HOME (or TREERIG_CONTROL_HOME, if you set it) to a directory that is not inside a git work tree. Nothing was removed.
Refusing to remove <target>: <path> is owned by uid <n>, not by you (uid <m>) / can be written by its group or others (mode <mode>), so the teardown pin is not private to you. Do one of these: fix its owner and mode; delete <control home>/teardown/ and pin again with <pin command>; or move the control home to a local filesystem with TREERIG_CONTROL_HOME. Nothing was removed.
Refusing to remove <target>: could not run the pinned teardown binary <path> (<error>). If the filesystem holding the control home (<control home>) cannot run programs, remount it with exec, or move the control home with TREERIG_CONTROL_HOME. Nothing was removed.
Refusing to remove <target>: could not run the pinned teardown binary <path> (<error>). treerig runs the file it verified through /proc/self/fd, and /proc is not available to this process; mount /proc, or run treerig where /proc is available. Nothing was removed.
Refusing to remove <target>: could not run the pinned teardown binary <path> (<error>). Pin it again with <re-pin command>. Nothing was removed.
Refusing to remove <target>: <why the control home could not be resolved>. Nothing was removed.
Refusing to remove <target>: could not tell which treerig build this is (<error>). Nothing was removed.
Refusing --dev-teardown: this is a pinned teardown binary. Nothing was removed.
```

The no-pin row is only ever printed for a development build. A release build with
no pin does not refuse; a broken pin refuses it like any other build. `<name>` is
the invoked name (`treerig` or `trig`). The row is written on continuation lines,
which the logger indents. `<pin command>` is `pinCommandFor` for the running version and
`<re-pin command>` is `repinCommand` (both above); `status` and `doctor` use the
same functions.

The ownership row, written as a list ("Do one of these: …; …; or …"), offers
three ways out, each enough on its own: fix the owner and mode; delete `teardown/`
and pin again (which makes a fresh private store, so it is offered only when the
offending path is inside `teardown/`, not when it is the control home itself);
or move the control home to a local filesystem (for a root-squashed NFS home or
an idmapped mount, where the owner cannot be fixed). The control-home variant
keeps the plain sentence "Fix its owner and mode, or move the control home to a
local filesystem with TREERIG_CONTROL_HOME." A directory is written with a
trailing slash wherever it is named in the ownership and location refusals.

The first of the three "could not run" rows is for an `EACCES` or `ENOEXEC` from
the exec (a mount that cannot run programs, or a file the kernel will not run);
the second for an `ENOENT` on Linux, where the exec path is under `/proc` and a
process without `/proc` has no way to run the file it verified (running the stored
path instead would give up the guarantee); every other exec error, and a file that
was replaced since it was verified (macOS), takes the third. `<error>` is the
system error without the path.

A newer pin gets `state.md`'s refusal as it stands. When the running build is
newer than the pin, the refusals that read the pin and found it intact (the
binary is missing, different, not a regular file or unreadable, and the pin has
no binary for this platform) add the hint sentence from `status` after their next
step, before "Nothing was removed." A newer or foreign pin cannot be described,
and a file pin's release is a free label, so neither adds it. A pinned
release older than the registrations in use refuses them with `state.md`'s
"Upgrade treerig", which for a pinned child means updating the pin with `teardown pin`.

## The `teardown run` contract (#210)

Decision 1 of the 1.0 command line ([cli-1.0.md](cli-1.0.md), "remove") widens
what the pin is trusted to do: the pinned binary no longer only tears down what
treerig created, it resolves the worktree, checks its directory, asks, tears
down and removes the directory. That needs an interface a gate and a pin of
different releases can both rely on, so the gate stops handing the pin the
user's own `worktree remove` arguments and calls a stable, hidden form instead.
This section is that interface. The rest of this note describes the gate that
exists; the paragraphs here say, each time, which part is **today** and which
is **target**, and "Order of work" says which of #210's steps builds it.

**Before step 3.** The gate `exec`ed the pinned binary with the caller's argv,
less `-v`, `--verbose` and `--progress` (`pinnedChildArgs`, with
`removeValueFlags`), so what a pin could be asked to do was whatever its own
`worktree remove` accepted that day, and whether an old pin needed a
`treerig.toml` was a guess from comparing versions (`needsConfigHint`). Step 3
replaced both, and deleted them with their tests. What has not changed: a
release build with no pin runs in its own process, but not in place:
`relocateAndReexec` first copies its own bytes into `<control home>/bin/<sha256>`
and re-executes that copy, so a worktree's directory cannot delete the program
removing it (decision 10). The 1.0 design
says such a build "runs the same code in its own process"; that is true of the
code, and the process is the relocated copy.

**Today, from steps 2a and 2b.** `teardown run` exists, hidden, with the form
below. It does the removal `worktree remove` does, through the same code, behind
the same gate ("The gate when `teardown run` is run directly").

**Today, from step 3a.** The gate runs the stored binary with `teardown run
--contract` before the exec ("The probe"), and a pin that answers contract 1 is
`exec`ed with `teardown run`'s argv built from the parsed options ("The child's
argv"). A higher number, a timeout and any answer treerig does not recognise are
refused, and so are `--domain` and `--label-namespace` with a contract-1 pin. A
clean exit 1 is a 0.1.x release, which step 3b runs by its own form.

**Today, from step 3b.** A 0.1.x pin gets `worktree remove <uuid>` from the
target's main worktree ("The 0.1.x fallback"), and `pinnedChildArgs`,
`removeValueFlags`, `PinnedChildValueFlags`, `needsConfigHint` and
`pinWalkFindsConfig` are gone. The gate stays exec-first and lock-free: it is
still the first act of the command, before `Context` and before any lock, and
nothing of the invoked build runs after it.

### The form

```
treerig teardown run [--yes] [--keep-directory] [--gone [--all]] [-v] [--config <path>] -- [<worktree>]
treerig teardown run --contract
```

The worktree is always the argument after `--`, which the gate always passes, so
a text that starts with a hyphen is never read as a flag; a person typing the
form may leave the `--` out.

Hidden (today: it is in no help screen and no completion, and its flags are
hidden too), and this note and the 1.0 design are its documentation. Today it
declares every flag below, and adds `--dev-teardown`, which only a person types
and a pinned child refuses; `--domain` and `--label-namespace` are not declared,
so they are an unknown flag. It is a permanent contract (see "Freezing it"):
users never type it, but every build from the first release candidate on
can be asked to run it by every other, years apart.

- **`<worktree>`** is the text the user gave `remove`, unchanged (a UUID, host,
  path or slug). The pinned binary resolves it, and a path is read against the
  working directory, which the gate leaves as it is. With none, the worktree the
  command runs in.
- **`--yes`, `--keep-directory`, `--gone`, `--all`** mean what they mean for
  `remove` ([cli-1.0.md](cli-1.0.md)). `--all` needs `--gone`; `--gone` takes no
  `<worktree>`. Until #211 gives `remove` those flags, the contract declares
  them, and today `teardown run` refuses each by name with exit 1, removing
  nothing (for example "--gone is not available in this build: remove each
  worktree by name."), so the gate never passes one and nothing is half-wired
  (see "A pin and a contract number it does not match").
- **`-v`** only; `--progress` and `--dev-teardown` are never passed. `--dev-teardown`
  is a per-invocation flag of the invoked build and is refused by a pinned child
  (check 1).
- **`--config <path>`** is two arguments, the flag and its value, never
  `--config=<path>`. The gate passes it only when the user gave one.
- **No other flag.** In particular not `--domain` or `--label-namespace`: see
  "A pin and a contract number it does not match".
- **`--contract`** is a probe, not a removal: it takes no other argument, prints
  one line to stdout and does nothing else. It reads no `treerig.toml`, takes no
  lock, and touches neither Git nor Docker. Today (step 2b) it is built as
  that, and builds nothing to answer: no `Env`, so no working directory,
  environment or terminal is read, and no gate or treerig home is reached. With
  any other argument or flag, `-v` and `--progress` included, it is a usage
  error ("--contract takes no other argument or flag."), exit 1, and prints
  nothing. The number is `teardown.ContractNumber`, which the step 3
  probe shares; the line is `teardown.ContractLine`.

**Exit codes.** 0 when everything in the plan was done, a directory the plan
said it would keep included. 1 for most other things: a refusal (the gate's own included), a failed
teardown, a recheck that stopped it, Git refusing what the preflight did not
foresee, a declined prompt, no terminal without `--yes`, and a usage error (an
unknown flag, `--all` without `--gone`, `--gone --all --yes`). Three more are part of
the contract, because the pinned code produces them and scripts read them: 124
when Docker or Compose does not answer within its time limit (`run.Failure`'s
code, as for `down`), and 130, 143 or 129 when SIGINT, SIGTERM or SIGHUP ends it,
as for `dev`. The gate's own refusals are 1, never 124. A new code would be a
new contract number.

**Streams.** stdout carries nothing, except `--contract`'s one line. The plan,
the prompt, the progress and every error go to stderr, with the prefixes and
wording of `remove`, since the pinned code is what prints them: that is why a
pin changes what the user reads. `-v` adds what `remove -v` adds.

**It does the whole removal.** The steps in [cli-1.0.md](cli-1.0.md), "The steps,
in the pinned binary", run in the pinned binary, in its process, under its own
locks. So trusted code decides what the prompt says and which directory is
removed, and a branch's code decides neither. Ownership is unchanged: labels,
never names (Rule 5 above).

### The probe

Before the exec, after check 4's location and ownership checks and before the
notice, the gate runs the stored binary with `teardown run --contract`:

- **Through the verified descriptor, from one `Binary`.** The gate opens and
  hashes the stored file once and uses that descriptor for the probe and for the
  exec. On Linux each is started from the descriptor's `/proc/self/fd/<n>` path
  (the forked child resolves it before the close-on-exec descriptor closes, as the
  exec does; the Linux integration test proves it). macOS has no `fexecve`, so
  there the path is re-checked with `os.SameFile` immediately before the probe
  and again immediately before the exec; a pin replaced in between refuses, as
  check 1 does. The exec keeps the caller's `argv[0]`; the probe, run through
  `Runner`, cannot set it and needs no program name for `--contract`. A probe
  that ran a different file than the exec would be no proof.
- **Through `Env.Runner`.** The probe is a child the gate waits for, not an
  `exec`, and `run.Runner` already gives what it needs: `Timeout`, `OutputLimit`
  (the child is stopped when a stream passes it), `KillAfter`, and `osrun`'s
  session-leader children stopped by process group. `osrun` drains the group
  (SIGTERM, then SIGKILL after `KillAfter`) after a timeout, for an interactive
  child and, since step 3a, after an output overflow, for every caller and not
  behind a `Spec` option: it used to send one SIGTERM, and a grandchild that
  ignores it outlived the probe. So a probe stopped for its timeout or its
  output is gone before the gate refuses, or the drain ends in an error that
  names what is left (the gate refuses with it). A probe that exits on its own
  is not drained: what it started in the background can outlive it, as `osrun`
  leaves any child's background processes. A test that floods stdout from a
  child that has started a SIGTERM-ignoring one covers the drain (`osrun`, and the gate through a
  built stand-in). The fakes in `internal/run/fakerun` are the seam: the gate's tests
  answer the probe, hang it, flood it or fail to start it without a process; the
  stand-ins in `teardown_probe_integration_test.go` (`internal/cli` and
  `internal/commands`) cover what a fake cannot reach: the descriptor, the
  environment the child sees, and a probe that never answers, whose timeout a
  test shortens (`SetProbeTimeoutForTest`). The
  `Spec` is `Timeout` 30 s (a first run of a fresh binary on macOS can be slow,
  a Gatekeeper scan among the reasons), `OutputLimit` 4 KiB, `KillAfter` 2 s,
  `AllowFailure`, no `Input`, and `Dir` the pin store's `teardown/`, never the
  worktree. `osrun` runs a path written as `/proc/self/fd/<n>` as it is (step 3a's
  integration tests run the probe and the exec through it), so no `Spec` option
  and no second runner were needed.
- **A named environment, not `GitEnvironment`.** `registry.GitEnvironment` keeps
  `XDG_CONFIG_HOME` and some `GIT_*` names and sets `GIT_OPTIONAL_LOCKS`, none of
  which belongs here. The probe's list is: `PATH`, `HOME`, `TMPDIR`, `LANG`, the
  `LC_*` names other than `LC_ALL`, `LC_ALL=C`, and `TREERIG_HOME` and
  `TREERIG_CONTROL_HOME` when set, so a scratch home stays the probe's home and
  the probe can never fall back to the real one. No `GIT_*`, no `XDG_*`, and so
  no `LD_*`, `DYLD_*`, `GODEBUG` or `GOFLAGS`. It is read from `env.Environ`,
  like `childEnviron`; the gate reads no other variable.
- **Never `--help`.** cobra answers `--help` before it checks the arguments, so a
  0.1.x binary exits 0 for `teardown run --help` (it prints `teardown`'s help).
  An answer to `--help` is no evidence of a contract, and the gate never asks it.

The outcome is decided by the child's stdout and how it ended, and nothing else:

| What the probe gave | The gate |
| --- | --- |
| Stdout exactly `treerig-teardown-run 1` and a newline, exit 0 | Contract 1: the stable form. |
| Stdout whose first line is `treerig-teardown-run <N>` with N an integer above 1 (digits only, no leading zero, small enough to hold) and nothing else on the line, from a probe that exited by itself, whatever the exit code or the lines after it | Refuses: the pin is newer than this treerig (below). Never the 0.1.x path. |
| A clean exit 1 (not a signal, not a timeout) and stdout without that prefix | The pin has no stable form: the 0.1.x path (below). |
| Anything else: the contract-1 line with another exit code or more lines, the prefix with an N that is not such an integer (zero, one, a leading zero, trailing text, too large to hold) or with an exit code and lines that make it none of the rows above, another exit code, death by a signal, a crash, a timeout, output past the cap, a failure to start | Refuses as not recognised (or with the timeout or could-not-run text), removing nothing. Never the 0.1.x path. |

The rows do not overlap: a probe that timed out, died by a signal or passed the
output cap takes the fourth row whatever it printed, so each outcome has one
message. Only the third row is the 0.1.x path, and only a clean, quick, non-matching
failure reaches it: an old binary rejects the unknown command at once, so silence,
a crash or an odd code is a broken pin, not an old one, and guessing would run
an old binary with the wrong shape. The row rests on v0.1.0 exiting 1 for
`teardown run --contract`; step 3b recorded its real output, `--help`,
`teardown run --help`, `worktree remove --help` and `--version` from the release
(`internal/commands/testdata/oldpin`, and its README says how to regenerate
them), and v0.1.0 answers as the row says (checked 2026-12-12). The recorded
fixtures cover v0.1.0 and `v0.1.0-rc.3`, the first pre-release with a gate and no
`teardown run`; rc pins and release pins take the same path, since the probe
reads the binary and never the label. The v0.1.0 archive SHA-256s are the ones
`release-smoke.sh` commits (#243): the fixture's `release.txt` repeats the
`linux_amd64` one, and `TestOldPinReleaseHashes` asserts the two agree. That
script holds no `v0.1.0-rc.3` hash, so rc.3's is committed in its own
`release.txt`, copied from that release's `checksums.txt`, and the regeneration
script checks both archives against the committed values before it runs a
binary.

What the gate prints:

```
Refusing to remove <target>: the pinned teardown binary is newer than this treerig (removal contract <N>; this build knows 1). Update treerig and run it again, or pin a release this build knows: `<name> teardown pin --release <version>`. Nothing was removed.
Refusing to remove <target>: the pinned teardown binary <path> did not answer `teardown run --contract` within 30 seconds, so treerig cannot tell which removal contract it speaks. Nothing was removed, and it is safe to run this again. If it keeps happening, pin it again with <re-pin command>.
Refusing to remove <target>: the pinned teardown binary <path> gave an answer to `teardown run --contract` that treerig does not recognise (<how it ended>). Pin it again with <re-pin command>. Nothing was removed.
```

`<N>` is always an integer above 1: a prefix with anything else, an unreadable
number included, is the not-recognised message, never the newer one. `<how it
ended>` is "it exited with code <n> and printed "<first line>"" (or "printed
nothing"), "it was ended by <signal>", or "it printed more than 4 KB and was
stopped". The newer-pin message names neither `<pin command>`
(`--latest`, which cannot select an older release) nor `<re-pin command>`
(which pins the same newer release again). It gives `teardown pin --release
<version>`, the existing flag ("Flags" above), with `<version>` printed as is
for the user to fill in, since this build cannot know which older release
they want. The other two messages use `<re-pin command>`, as the gate's other
refusals do.
A probe that cannot be started reuses the exec's refusals: the `EACCES` or
`ENOEXEC` row (remount with exec), the Linux `ENOENT` row (`/proc`), and the
generic "could not run the pinned teardown binary" row for the rest, so there is
one wording per cause.

The probe runs on every removal, once, and the answer is stored nowhere, so a
pin replaced between two removals is asked again. The pin's record gains no
contract field: the stored binary is the authority, and a second record could
disagree with it.

### The gate when `teardown run` is run directly

`teardown run` is not a way around the gate. Run by a person, it goes through
`teardownGate` exactly as `remove` does, with the same Env seams, and it
proceeds only as the pinned binary (check 1), the relocated `--dev-teardown`
copy (check 2) or a release build with no pin, relocated through `bin/`; a
development build with no pin refuses with the same text. Its `--gone` is no
exception. It also applies `remove`'s rules to its own arguments, so `teardown
run --gone --all` refuses `--yes` however it is reached. The gate is a function
of the process's identity, not of who called it: the pinned child the parent
exec'd takes check 1 on the same code path as one a person starts by hand. Only
the removing form is gated: `--contract` removes nothing and answers without it.
Today (steps 2a and 2b), `TestTeardownRunGate` and the gate's integration test cover the
direct run and `--gone --all --yes`. `TestTeardownRunContract` (in process, in
`internal/cli`) and `TestTeardownRunContractThroughBinaries` (the gate's
integration test) show `--contract` answering under every gate setup, a
development build with no pin included; `TestTeardownRunContractTakesNothingElse`
shows it refused with anything else. The usage errors and the unwired flags are
checked before the gate, since neither can remove anything: `--all` without
`--gone`, `--gone` with a worktree and `--gone --all --yes` are usage errors
first, then `--keep-directory` and `--gone` are refused by name, each with what
to do today (`--keep-directory`: this build never removes the worktree's
directory; `--gone`: remove each worktree by name). When a person runs
`teardown run` directly, the gate treats the run as the removal it asks for: a
pin that answers contract 1 is handed the stable argv (step 3a), and a 0.1.x
release gets `worktree remove <uuid>` as for `worktree remove` (step 3b; a test
with a fake old pin pins this).

### The child's argv

The child's arguments are built from the parsed `RemoveOptions`, not filtered
from `env.Args`: `argv[0]` as the caller had it, then `teardown run`, then `--yes`,
`--keep-directory`, `--gone`, `--all` and `-v` when set, then `--config <path>`
when the user gave one, then `--`, then the worktree text if there was one. The
`--` is always there, so a worktree text that starts with a hyphen (`remove --yes
-- -v`) stays the target and is never read as a flag. Nothing
the user typed reaches the pin by being typed, so a flag this build does not model
cannot leak through. This is built (step 3a) for a contract-1 pin, and step
3b deleted `pinnedChildArgs`, `removeValueFlags` and `PinnedChildValueFlags`
with their tests. The environment is still the
caller's less `LD_*`, `DYLD_*`, `GODEBUG` and `GOFLAGS`. The strings the stable
path prints (the notice, the child's line) are the ones "The two lines" gives;
the stable form adds none.

### A pin and a contract number it does not match

Today (step 3a) the refusal of a higher number, the refusal of `--domain` and
`--label-namespace` with a contract-1 pin and the three probe refusals are
built; what a 0.1.x pin gets is "The 0.1.x fallback" (step 3b).

- **A higher number is refused**, with the first message above. A pin that answers
  a number this build does not know may do things this gate cannot describe or
  check, and the 0.1.x path would run it with a stale argument shape. Both fixes
  are real: a build newer than the pin is the usual case, and a pin newer than the
  build is a downgrade or a stale install, which updating treerig handles.
- **A flag a newer build passes.** Each flag of the contract has the number it
  arrived in. The gate never passes a flag the probed pin's number does not
  include: if the user gave one (a later build's), the gate refuses before the
  exec, naming the flag and giving `<pin command>`, since silently dropping a flag
  that changes what is removed is worse than refusing. A pin that does not know a
  flag it was passed anyway rejects it as unknown, exit 1, before it removes
  anything; through the gate that does not arise.
- **A contract-1 pin and the transitional flags.** `--domain` and
  `--label-namespace` exist on `worktree remove` until #211 removes them, and
  contract 1 does not declare them, so the permanent contract carries nothing
  transitional. A contract-1 pin therefore refuses a removal that used one, before
  the exec, with the template and the reason "the pinned teardown binary does not
  take `--domain`. Name the worktree by its UUID or host instead." (for
  `--label-namespace`: "…does not take `--label-namespace`; it reads the label
  namespace from the registration. Run the removal without it."). A release build with no pin, and the relocated `--dev-teardown`
  build, run in their own process and still accept both until #211. The 0.1.x path
  is different: see below.
- **New flags are new numbers.** Adding a flag, or changing what one does, is a
  new contract number; an old number keeps meaning exactly what it meant.
- **Before #211, `--keep-directory` and `--gone` are declared and refused** with
  "`--keep-directory` is not available in this build: <what to do today>." (the flag's own name in the
  message, and every message ends with a period), exit 1. A pin built before #211 therefore answers contract 1 yet
  refuses flags a later contract-1 pin accepts. That is safe only because no
  release ships between #210 step 2a and #211, so no user holds such a pin; the
  freeze review checks it. Usage errors are checked first: `--gone --all --yes`
  and `--all` without `--gone` fail as usage errors even with an unwired flag.

### The 0.1.x fallback

A pin whose probe gives the third row is a 0.1.x release. It knows only `worktree
remove`, reads a `treerig.toml` first and takes a slug or a UUID. The gate
does what it can safely do for it (`planOldPin`,
`internal/commands/teardown_oldpin.go`):

1. Resolves the worktree to its UUID and its main worktree read-only, in the
   gate's own process, with the same Git options and allow-listed environment as
   the pinned steps (`-c core.fsmonitor=false -c core.hooksPath=/dev/null`, no
   `GIT_*`). A `--domain` the user gave narrows the slug here, as the resolver
   does, and is then dropped: the UUID needs no domain.
2. Changes into the target's main worktree, since `exec` keeps the working
   directory and a 0.1.x pin finds its `treerig.toml` from there, and passes
   `--config <that worktree's treerig.toml>`. A `--config` the user gave wins:
   the gate makes it absolute against the original (physical) working directory
   before it changes into the main worktree, and passes it instead. A relative or
   empty `TREERIG_HOME` or `TREERIG_CONTROL_HOME` would mean another directory to
   the old pin, which joins them to its working directory, so the gate sets each
   one the environment has to the absolute value it resolved, and `PWD` to the
   main worktree. The main worktree
   is the parent of the repository's common Git directory, found by Git from the
   worktree's recorded directory (`IdentityService.MainWorktree`); a bare
   repository has none. The change of directory (`Env.Chdir`, which is
   `os.Chdir` only where `Exec` is wired) comes after every refusal that can be
   known beforehand and before the notice, so no refusal follows the notice
   except the exec's own failure.
3. Prints, before the notice, that the pin predates directory removal and keeps
   the directory, naming `<pin command>` (this lands with #211 step 4, with the
   wording of [cli-1.0.md](cli-1.0.md), "remove").
4. Execs `worktree remove <uuid>`, with `--yes` only if the user passed it, so
   the old binary still asks in its own code, and `--label-namespace` if the user
   gave one, since that names what to delete. Nothing else is passed: not `-v` or
   `--progress`, which the old binary rejects.

When the target is not registered the gate has no UUID, so it does none of the
resolution: it passes the user's identifier as typed, with the working directory,
any `--config`, `--domain`, `--yes` and `--label-namespace` as they were, and the
old binary reports its own "not registered" or "No treerig.toml found" and
removes nothing. It refuses, giving `<pin command>`, when the main worktree
cannot be found, when its `treerig.toml` cannot be found and no `--config` was
given, and for `--gone` (from #211), since one exec cannot loop over several
worktrees and the old binary has no such flag. `--keep-directory` and `--gone`
stay unwired until #211, so until then the gate has no flag to refuse on this
path. This replaced `needsConfigHint`, which step 3b removed. A name that is
ambiguous, or a registry that cannot be read (a corrupt record, Git failing), is
refused with that reason; only a directory outside every repository, or a
repository that never registered this worktree, is "not registered".

**What proves it.** Release smoke can run only the unregistered case (step 4a: no
registry, v0.1.0 pinned, exit non-zero, nothing removed), so the registered path
(the resolution, the working directory, `--config`, `--yes`, `--label-namespace`,
the dropped `--domain`) is proved by a fake old pin that records its argv,
working directory and environment, against a registry fixture, in the gate's
tests, with v0.1.0's recorded answers as the probe fixture. The real-machine
check, a real 0.1.x pin removing a real worktree, is the `docker-old-pin` job
(see "CI").

**Today** all of this is built except the notice of item 3, which arrives with
#211. The registered case is `TestTeardownGateOldPin` (in process, against the
fixture's Git) and `TestTeardownGateOldPinThroughProcesses` (a stand-in pin built
for the machine, run through a built binary and a real repository, recording its
argv, working directory and environment); the real v0.1.0 binary removing a real
worktree is `TestRealV010PinRemovesARealWorktree`.

### A removal by an old pin leaves a marker

The `.removing` marker (state.md) is written by a build that knows it. A 0.1.x
pin does not write one, and a removal it runs that fails or is interrupted
leaves the registration as it always did. The reverse matters here: if a new
build wrote a marker and an old pin then finishes the removal, deleting the
registration, the marker stays behind. That marker is harmless. A marker no
registration points at is never listed (`list` enumerates registrations, not
markers), and a later `up` in a worktree that registers again clears the marker
it finds, as state.md says. The new build does not sweep it: a marker is
evidence an interrupted removal can be told from a never-run worktree, and
deleting state it did not just write because a different build ran is the kind of
guess this note avoids. The test simulates the old
pin's deletion (a fake that removes the registration and nothing else) with the
marker in place, then asserts `list` shows nothing and an `up` clears it.

### Freezing it

After #211 step 5, when `remove`'s steps and flags are final, a review of
`teardown run`'s arguments and exit codes happens before the release candidate.
`--dev-teardown` is declared on `teardown run` for direct development runs and
stays out of the frozen form, because the gate never passes it.
From that review on the contract is frozen: contract number 1 means exactly the
form, exit codes and streams above, a change is a new number, and an old number
is never reused. Until then it can change, and no release ships a pin built
before the review, so there is nothing to migrate. The review is the only work
of step 5.

## The developer escape hatch

`treerig worktree remove --dev-teardown` ("remove with this build's own code, not a
pinned teardown binary") runs this build's own teardown, relocated through `bin/`
so a deleted checkout cannot delete the running program. The parent prints, on
stderr, once, before the confirmation prompt; the relocated copy is silent
(check 2):

```
Removing with this build's own code (version <version>, sha256 <hash>), not a pinned teardown binary: code from this build runs during the removal.
```

It must never become:

- a key in `settings.toml` or `treerig.toml` (`treerig.toml` is branch content, so the
  worktree would authorise itself);
- an environment variable;
- implied by a development version, `go run`, a missing pin (a development build
  refuses instead), a missing terminal or `--yes`;
- remembered between invocations;
- passed down to a pinned child (check 1 refuses it).

`TestDevTeardownIsOnlyAFlag` (`internal/style`) walks the module's string
literals and the published config schema, and fails if an environment-variable
shaped name mentions it anywhere, or if it appears at all in the packages that
define configuration keys or read the environment (`internal/config`,
`settings`, `shape`, `layout`, `cmd/treerig`). `TestTeardownGate` in
`internal/cli` also runs a build with the obvious variable names set and sees the
refusal unchanged.

## Packages

| Package | Holds |
| --- | --- |
| `internal/teardown` | The pin file (read, classify, write, merge), the sweep, the status report's integrity check, and the verified, executable descriptor the gate runs (`OpenBinary`, `Binary.ExecPath`). |
| `internal/releasefetch` | The fetcher interface, `checksums.txt` parsing, the cosign policy and its runner, archive extraction. |
| `internal/semver` | The version comparer. |
| `internal/commands` | `teardown pin`, `teardown status`, and the gate (`teardownGate`, called first by `Remove`) with its refusals. |
| `internal/cli` | The command tree and the HTTP client. |
| `internal/layout`, `internal/files`, `internal/stateformat` | `TeardownDir` and `PinPath`; `SecureTeardownDirectory`; `TeardownPin`. |

## Platforms

| Concern | Position |
| --- | --- |
| linux amd64, arm64 | Each has its own platform entry. A pin made on one has no `binary_sha256` for the other; the gate refuses there and names the fix. |
| macOS quarantine | A Go HTTP client does not set `com.apple.quarantine`, and a `--file` copy carries no xattr; the user's `--sha256` is the approval. treerig never runs `xattr`. |
| macOS signing | The Go linker ad-hoc-signs darwin/arm64 binaries and the signature is in the Mach-O, so a copy executes. Releases are not Developer-ID signed or notarized. Any future signing step runs before archiving (`release.md`), so the digests describe the signed bytes. |
| noexec control home | `teardown pin` and `teardown status` warn, from statfs flags (`ST_NOEXEC` on Linux, `MNT_NOEXEC` on macOS) and without executing anything, when the control home's filesystem is mounted noexec; `doctor` has a line for it. Exec fails with `EACCES` or `ENOEXEC` and the gate refuses with the first "could not run" row above, naming the control home and `TREERIG_CONTROL_HOME` as the other way out. `--dev-teardown` relocates into the same filesystem and does not help. `teardown pin` never executes the stored binary (it only checks its headers, `teardown.CheckExecutable`, before storing), so the EACCES or ENOEXEC of a filesystem that cannot run programs first appears at the gate (#146), which owns the mapping to that refusal. Executing the binary at pin time to find out earlier was rejected: it would add an exec with its own argv, environment and timeout to a command that otherwise runs only cosign, to report a failure the gate must report anyway, and the gate's tests are where the mapping is pinned. |
| `/proc` (Linux) | The gate runs the verified file as `/proc/self/fd/<n>`, so a process with no `/proc` cannot run it; an `ENOENT` from the exec on Linux says so rather than blaming the pin. |
| Homebrew | Builds from the source archive, so its binary is not the release binary and is never the pin. A Homebrew user pins once, and again after an upgrade. |
| deb, rpm, apk | `/usr/bin/treerig` is the release binary (checked in the snapshot, below). The user still runs `teardown pin`. |
| TOCTOU | On Linux the gate hashes the descriptor it opened and executes that same descriptor, so a replaced path cannot change what runs. macOS cannot execute a descriptor, so it hashes the descriptor, re-checks right before the exec that the path still names the same file, and executes the path; the instants between that check and the exec are not closed, and a copy would not close them either, since it too must be executed by path. In both cases the gate now requires the control home, `teardown/`, `pin.json` and the stored binary to be owned by the effective user and not writable by group or others (treerig creates them `0700`/`0600`, but it no longer assumes it), and a control home outside every git work tree; a process of the same user that can swap the file can still edit the pin. Accepted, as is an in-place write to the verified inode by a process of the same user. |

## Bootstrap

The first pre-release, `v0.1.0-rc.2`, is cut before the gate exists, so it cannot
contain it. (`v0.1.0-rc.1` was tagged first, but its workflow never started, so
it has no release.) A pinned child of a release without the gate runs the relocation of
its own bytes through `bin/` and then proceeds; that is accepted, because the
bytes are the pinned bytes and no unpinned code runs. The first release that
contains the gate is the one cut after #146 lands (`v0.1.0-rc.3` or later), and #147
pins that release. `rc.2` is what the pin store, `teardown pin --release` and `status`
meet a real signature, real URLs and real macOS binaries on. Both are
pre-releases, which `install.sh`, Homebrew and `--latest` skip, so they are
pinned with an explicit `--release`. The first stable release, `v0.1.0`, is the
first that `--latest` finds.

## Testing

| Piece | How |
| --- | --- |
| Pin format, versions, refusals | Unit tests with `testdata` fixtures: round trip, newer, foreign, unknown key, bad fields, modes; the constant is pinned by `stateformat`'s test. |
| Update rules and the sweep | Unit tests: merge, replace, downgrade; the sweep keeps the pin's binaries and the grace window and touches only 64-hex regular files, never a symlink. |
| Download and extraction | `httptest` TLS server serving a release laid out per `release.md` (`releasefetch/releasetest`: four platform archives, a `checksums.txt` listing them, a placeholder bundle), with a client trusting its certificate; a 404, a redirect to `http`, size caps, a `--latest` that is overtaken by a newer release, hostile archives (links, absolute names, `..`, duplicates, a missing `treerig`, devices, oversize and decompression bombs), a bad archive digest and a signature for another tag. Through the entry point: the built binary downloads through the proxy `HTTPS_PROXY` names. |
| cosign | A real cosign 3 with a throwaway key (see "CI"), skipped without one; and `fakerun`, which asserts the exact argv, the absolute path, the PATH-resolved path being the one run, the refusal of a path inside a worktree root, the checkout or the control home (including a sibling name that shares a prefix, which is not inside, and one directory reached by two spellings, which is: `TestLocateContainment` uses `/proc/self/root` on Linux, and no darwin case-difference test exists), the version check, the exact allowlisted environment of both cosign calls (`TestLocate`, `TestTeardownPinRelease`), the timeouts and the stderr in the refusal. |
| The gate | Unit tests with `Env.Executable` and `Env.Exec` fakes: the order of checks 1 to 4 (a pinned child with an absent, unreadable, newer, foreign or non-naming pin refuses), the exact refusal text, that `Context` is never built on a refusal, the location and ownership refusals (`teardown.CheckLocation`, `CheckOwnership`, with a stand-in euid), the filtered environment, the runnable no-pin text for a release and a development build, and the exec errors. `TestTeardownRunGate` takes a direct `teardown run` through each of those branches and checks it answers as `worktree remove` does. `TestTeardownGate` in `internal/cli` repeats the location case with `TREERIG_CONTROL_HOME` pointing into a checkout that holds a valid pin, and runs with the control home reached through a symlinked directory, with a timeout, to show a pinned child recognises itself instead of exec-ing in a loop. |
| Pinned code ran | `TestTeardownGate` in `internal/cli` (integration): two builds, the pinned one stamped `pinned-test` and the invoking one `invoked-9.9.9`, run as `trig`; it asserts the two lines, that only the pinned build can print its version, the refusals, the `EACCES` mapping (a stored binary that hashes right but has no execute bit) and that `--dev-teardown` is the only way around. No Docker. |
| Snapshot | See "CI". |

### CI

The `release-snapshot` job has a SHA-pinned `sigstore/cosign-installer` step
(the commit `release.yml` pins) with `cosign-release: v3.0.6` (the version
`release.md` fixes), and pins the snapshot after "Verify the artifacts" (the
reproducibility step's `--clean` wipes `dist/`). A test in `internal/commands`
(`TestTeardownPinSnapshot`), given the `dist/` path and the snapshot's version in
`TREERIG_SNAPSHOT_DIST` and `TREERIG_SNAPSHOT_VERSION`, serves `dist/` over an
`httptest` TLS server (`releasefetch/releasetest`) and runs
`teardown pin --release` against it. It asserts all four `archive_sha256` values
equal `checksums.txt` and the host's `binary_sha256` equals the hash of the built
`treerig`. The installer commit and `cosign-release:` are set in `release.yml`,
`go.yml` and `release-smoke.yml`; `TestCosignPinnedTheSameInAllWorkflows` (`internal/style`) fails if
they differ.

- **Hermetic signing.** The test signs a copy of `checksums.txt` with a
  throwaway key and verifies with a test-only policy, so a real cosign runs end
  to end with no public Rekor or TSA and no network. In cosign 3, `sign-blob` has
  no `--tlog-upload` (cosign 2 does): the transparency log and timestamping come
  from the signing config. Run against cosign v3.0.6 (step 4), this works:

  ```
  cosign generate-key-pair                     # COSIGN_PASSWORD="" for no password
  cosign signing-config create --no-default-fulcio --no-default-oidc \
      --no-default-rekor --no-default-tsa --out signing-config.json
  cosign sign-blob --key cosign.key --bundle checksums.txt.sigstore.json \
      --signing-config signing-config.json --yes checksums.txt
  cosign verify-blob --key cosign.pub --bundle checksums.txt.sigstore.json \
      --insecure-ignore-tlog=true checksums.txt
  ```

  The signing config (`signing-config create`, with every default service
  removed) names no Rekor or TSA, so signing makes no request, and `verify-blob`
  accepts the key-signed, tlog-less bundle only with `--insecure-ignore-tlog`
  (without it: `not enough verified log entries from transparency log: 0 < 1`).
  The test-only policy lives in the test files (`keyPolicy` in
  `internal/commands/teardown_cosign_test.go`); no key mode exists in production
  code. The real keyless identity is first exercised at #147.
- **The snapshot binary through the gate.** After the pin tests, the job runs
  `TestSnapshotBinaryThroughTheGate` (`internal/cli`, `-tags integration`, with the
  same `TREERIG_SNAPSHOT_DIST` and `TREERIG_SNAPSHOT_VERSION`): it pins GoReleaser's
  own host binary (CGO_ENABLED=0, `-trimpath`) with `--file` into a scratch
  root and runs `worktree remove --yes` from an empty directory. The gate must print
  both lines, the second with the snapshot's version, which only a successful
  exec through `/proc/self/fd` (the stored path, on macOS) can produce; the
  removal then stops at the missing `treerig.toml`. The step checks its log for
  `--- PASS` and for any `--- SKIP`.
- **No silent skip.** The `release-snapshot` job sets `TREERIG_REQUIRE_COSIGN=1`,
  so a missing cosign, an unset `TREERIG_SNAPSHOT_DIST` or `TREERIG_SNAPSHOT_VERSION`,
  or a `dist/` without `checksums.txt` fails the tests instead of skipping them.
  The step also runs `go test -v` and checks its log: it fails unless
  `--- PASS:` appears for each of the four tests (`TestTeardownPinSnapshot`,
  `TestTeardownPinSnapshotTampering`, `TestTeardownPinWithRealCosign` and
  `TestTeardownPinWithRealCosignAndNoTrustRoot`), and on any `--- SKIP`, so a
  `-run` pattern that matches nothing fails too. Locally, without the variable,
  the tests skip.
- `packaging/verify-snapshot.sh` additionally asserts that the host's
  `/usr/bin/treerig` in the deb (and the rpm where `rpm2cpio` and `cpio` are
  present) hashes to the archive's `treerig`. Locally it says "skipped" where a
  reader is missing; with `CI` set (GitHub sets it) a missing reader fails, so the
  check cannot pass by not running. CONTRIBUTING.md's "Trying it without
  publishing" commands and its `release-signing` paragraph carry the pin flow and
  this check.
- The job runs the tests after "Verify the artifacts". They only read `dist/`, so
  the artifact upload that follows still sees every file.

- **A real 0.1.x pin removes a real worktree.** The `docker-old-pin` job runs
  `TestRealV010PinRemovesARealWorktree` (`internal/cli`, `-tags integration`) on
  every pull request that changes code. `release-smoke.sh fetch-old` fetches
  v0.1.0 and checks it against the SHA-256 the script commits; the archive is
  cached under that SHA-256 (`release-smoke.sh old-sha256` prints it) and
  checked again after a restore. The test builds this tree, pins that binary
  in a scratch treerig root, control home and port range, and brings up a
  linked worktree of one Compose service with a volume. `remove --yes`, run
  from the linked worktree, hands the pin `worktree remove <uuid>` from the
  main worktree with `--config`. The test then asks the daemon, by label, for
  a container, volume or network with the worktree's ownership labels, or with
  its Compose project, and for its registration; any left fails it. A
  `.removing` marker that remains is harmless, so the test asserts that `list
  --all` and `doctor` do not name the worktree.

  It starts the shared router, the daemon's one fixed Compose project, so it
  is not meant to run locally: it runs only under GitHub Actions and only in
  that job. The job sets `TREERIG_TEST_V010_REQUIRED=1`,
  `TREERIG_TEST_V010_BINARY` and `TREERIG_TEST_V010_ROOT` (the scratch
  directory holding the test's treerig root); elsewhere the test skips, and in
  the job a missing binary or daemon fails it. The test sweeps its label
  namespace and its router by label when it ends, and the job's last step
  (`if: always()`) does it again, since a timeout panic skips `t.Cleanup`. Both
  sweeps find the router's containers by the `router-home` label naming the
  test's treerig root, and sweep the networks and volumes of only the Compose
  project those containers belong to. The assertion, `requireNoOwnedResources`,
  takes its inventory as a parameter, so its own unit test runs without
  Docker, and the tests that follow can share it.

- **A worktree moves between v0.1.0 and this build.** The same job runs
  `TestV010WorktreeUpgradesToThisBuild` after the one above, with a label
  namespace (`dev.treerig-test-upgrade`), a port range and a scratch
  subdirectory of its own; the last step sweeps each test's router and both
  namespaces. v0.1.0 brings up a linked worktree and the router. This build
  must prove ownership from v0.1.0's labels: its `up` keeps the worktree's
  containers and volumes (the same identifiers before and after) and the
  router's containers and their `router-protocol` label, and its `down` keeps
  the volumes. The way back runs on that worktree before any pin exists:
  v0.1.0's `status`, `down` and `worktree remove` must exit 0 and leave nothing
  labelled, v0.1.0 being a release build that removes with itself. A second
  worktree, brought up by this build only, is removed through this build
  pinned to itself (`teardown pin --file`, as release smoke's `--pin file`
  does), and the test asks the daemon for anything either worktree owned.

**Only checkable after a tag:** the keyless identity against the real workflow,
the `releases/latest/download` redirect and asset URLs, execution on real
linux/arm64 and macOS arm64 hardware, and that a release contains the gate.

## Order of work

| Step | Depends on | Done when |
| --- | --- | --- |
| 1. This note, with the `state.md`, `release.md` and `AGENTS.md` entries and the pinned `cosign-release` | #29 | Merged |
| 2. Pin store: `layout.TeardownDir`/`PinPath`, `files.SecureTeardownDirectory`, `internal/teardown`, `internal/semver`, `stateformat.TeardownPin`, the sweep, the `state.md` refusal-table row | 1 | Round trip, newer, foreign, unknown key, update rules, modes, sweep and concurrent writers are tested |
| 3. `teardown pin --file` and `teardown status`, with the confirmation, goldens and `docs/teardown-pin.md` | 2 | A pin can be made from a local binary and `status` verifies it |
| 4. `teardown pin --release X.Y.Z` / `--latest`: `internal/releasefetch`, cosign, extraction, per-platform digests | 3 | Works against `httptest` and the snapshot's `dist/`; a wrong-tag signature, a bad digest, a missing or old cosign, a 404 and a hostile archive each refuse. The flag rules become: `--file` requires `--sha256` and `--release`; a download takes `--release` or `--latest`. So "Missing required flag: --file." (and its plural) changes to ask for a source, and `teardownPinCommand` and the goldens that quote it, the missing-flag ones included, change to `--latest` or `--release X.Y.Z`. The `httptest` base URL must end `/releases/download/v<release>/` (the pin store refuses any other), and its fixtures carry all four platforms' archive digests. The noexec mapping (an EACCES or ENOEXEC when the stored binary is first executed, naming the mount) belongs to the gate: pin never executes the stored binary (below). Delivered in step 4: the download forms, `teardownPinCommand` and the goldens that quote it |
| 5. CI: the cosign install, the snapshot pin flow, the package-hash check, CONTRIBUTING's list | 4 | Green on a pull request, with cosign required rather than skipped (the hermetic sign and verify flags were run against cosign v3.0.6 in step 4, and "CI" above matches them) |
| 6. **#146** (delivered) The gate for development builds and for any pin, and `--dev-teardown`; the relocation paragraph in `docs/worktrees.md`; every suite that runs `worktree remove` through a binary pins first | 3, 4, the first tag | A development build without a pin or the flag refuses with the exact text; a release build with no pin removes with itself; with a pin, any build runs the stored copy. Verify and execute through one descriptor or a copy: `teardown.InspectBinary` hashes the file it opened, but an exec of the path afterwards could run swapped bytes The gate must exec the pinned binary with the caller's `argv[0]` (as `worktree remove`'s relocation does, pinned by a test in `relocate_internal_test.go`), so the program name stays `trig` or `treerig` and does not become the hash path. Delivered as "How `worktree remove` uses it" says (the descriptor on Linux; a re-check on macOS, where nothing can execute a descriptor) |
| 6b. Cut `v0.1.0-rc.3` (or the first release after 6) | 6 merged | A release containing the gate is published |
| 7. **#147** Smoke test after a release | 6; merged before 6b for the automatic run | Passes on all three runners |
| 8. **#210** The `teardown run` contract, in five parts, steps 1 to 5 of that issue | 7 | Each below. Step 1 follows #262's first step, steps 2a to 5 follow #240, and steps 1 to 3 land before #211 |
| 8.1. Step 1: "The `teardown run` contract (#210)" and the 1.0 design's matching sentences | #262 step 1 | Merged, as this text; no code or golden changes |
| 8.2. Step 2a and step 2b (both delivered): hidden `teardown run`, the gate enforced when it is run directly (`--gone --all` refusing `--yes`) (2a); `teardown run --contract` (2b) | 8.1, #240 | The gate still `exec`s the old argv, so no 0.1.x pin stops working. Direct runs through every gate branch are tested (2a); `--contract`'s exact line, in process and through a built binary, under every gate setup and with the control home untouched, is tested (2b) |
| 8.3. Step 3, in two pull requests. **3a (delivered):** the probe, the stable path (argv built from `RemoveOptions`), the refusal of a higher number, the timeout and not-recognised refusals, the refusal of `--domain` and `--label-namespace` with a contract-1 pin, and `osrun` draining a stopped probe's group (overflow included). **3b (delivered, in two pull requests):** the 0.1.x path (`planOldPin`; `pinnedChildArgs`, `removeValueFlags`, `PinnedChildValueFlags`, `needsConfigHint` and `pinWalkFindsConfig` deleted) and the fixtures | 8.2, #243 | 3a: a pin answering `treerig-teardown-run 2` is refused as newer than this treerig and never takes the 0.1.x path; a build pinned to a real build takes the stable form (`teardown_probe_integration_test.go`; the probe and the exec run through `/proc/self/fd` on Linux, and through the re-checked path on macOS); a fake old pin that exits 1 for `teardown run --contract` with no prefix is still run with the caller's argv (until 3b, which changed it) (v0.1.0 exits 1: `unknown flag: --contract`, empty stdout, checked 2026-12-09, re-checked 2026-12-12); a hung probe (a built stand-in through the real runner, with the timeout shortened by `commands.SetProbeTimeoutForTest`), capped output and the environment allow-list are tested, and `osrun`'s drain after an overflow with a SIGTERM-ignoring child. 3b (all of it tested): a fake old pin takes the 0.1.x path (`TestTeardownGateOldPin`); the leftover marker is tested with fakes (`TestOldPinLeavesAMarkerThatIsHarmless`); v0.1.0's and `v0.1.0-rc.3`'s recorded `--contract`, `--help`, `--version`, `teardown run --help` and `worktree remove --help` outputs are the old path's fixture, with the tag, the archive's SHA-256 (v0.1.0's is the one `release-smoke.sh` commits, with a test that the two agree; rc.3's is committed beside its fixture) and a regeneration script beside them; the 0.1.x path's registered case is proved by a fake old pin that records its argv, working directory and environment (`TestTeardownGateOldPinThroughProcesses`) |
| 8.4. Step 4a: release-smoke with #243's `selftest`, from outside any repository with no `treerig.toml` and v0.1.0 pinned (`worktree list`, `worktree unlock` and `worktree remove <unregistered slug> --yes` exit non-zero and remove nothing); step 4b: the new build's own `list`, `unlock` and `remove` from outside any repository | 8.3 (4a); #211 and #213 (4b) | The smoke legs pass on a dispatch against v0.1.0. A real 0.1.x pin removing a real worktree is the `docker-old-pin` job (see [CI](#ci)) |
| 8.5. Step 5: the freeze review of `teardown run`'s arguments and exit codes | #211 step 5 | Done before the release candidate; the contract is frozen from there |

**#147** runs on `workflow_run` of the Release workflow (when it succeeded) and on
`workflow_dispatch` with a tag, not as part of the release. It uses SHA-pinned
actions and `permissions: contents: read`; takes the tag from
`github.event.workflow_run.head_branch` (or the dispatch input), checked against
the version pattern before use; and runs on `ubuntu-latest`, `ubuntu-24.04-arm` and `macos-latest`
with scratch `TREERIG_HOME` and `TREERIG_CONTROL_HOME`. It runs
`teardown pin --release <version> --yes` (explicit, since the tag is a
pre-release; `<version>` is the tag without its leading `v`, such as
`0.1.0-rc.3`), `status`, and a `worktree remove` with no terminal and no `--yes`, in a scratch checkout. It
stops at the gate's two lines: it asserts both, and accepts the refusal that
follows, so nothing is removed. (As built, the refusal is "not registered;
nothing to remove", which comes before the removal's `Inventory` asks Docker
anything; see "As built" below.) Two more legs, each with a fresh scratch control
home:

- **No pin.** `worktree remove` shows no refusal and neither pinned line, and
  stops at the same place; `teardown status --json` exits 0 and says
  `"removal": "this-build"` (the text form prints "will run this build"). The tag's version satisfies `semver.IsPublishedRelease`, so this
  leg shows the workflow's tag check (`release.yml`) and the predicate agree.
- **Corrupt pin.** Make a pin, corrupt its stored binary, and assert the refusal
  ("has sha256 …, not the pinned …"): a pin that exists is used by a release
  build too, and a broken one fails closed.

As built (`.github/workflows/release-smoke.yml`, with the checks in
`.github/scripts/release-smoke.sh`, which also runs against a local binary):

- The scratch checkout is not a registered worktree, so every `worktree remove`
  stops after the gate at "This worktree is not registered; nothing to remove",
  before it looks at Docker. That is the only stop the legs accept, except on
  macOS (no Docker on the runner), where "Docker is not available" is accepted
  too in case that order changes. The no-pin leg reads the JSON form of `status`
  (`"removal": "this-build"`), as #147 words it.
- A development build (a GoReleaser snapshot, which the script's `--dev-build`
  names) cannot show the no-pin leg's release behaviour, so for it that leg
  asserts the gate's refusal and `"removal": "refuse"` with exit 1 instead.
  `--pin file` pins the binary itself with `--file --sha256`, for a binary no
  release has: `teardown pin --release` has no supported way to point at a local
  server. `--base-url` (a local server for `fetch` and `latest`),
  `--no-signature-check` and `--no-packages` are the other local-testing
  options. None of them is for the release run: the script refuses them when
  `GITHUB_ACTIONS` is true, `release-smoke.yml` does not use them
  (`TestReleaseSmokeWorkflowUsesNoLocalTestingOptions`), and the one CI use,
  `go.yml`'s `release-snapshot` job running the legs against the snapshot on
  every pull request, says `--ci-snapshot`, which allows only `--pin file` and
  `--dev-build`.
- Beyond the three legs, each runner checks the release's artifacts: the
  keyless signature on `checksums.txt` (`cosign verify-blob` with the identity in
  `release.md`), every asset name the contract lists, the archive against its
  line, and on Linux that `/usr/bin/treerig` in the `.deb`, `.rpm` and `.apk` is
  the archive's `treerig`. A pre-release's package names differ between
  `checksums.txt` and the download URL (`release.md`, "A pre-release's package
  names"). The package code duplicates the small part of
  `packaging/verify-snapshot.sh` that does the same on `dist/`, on purpose: that
  script is tied to a snapshot's `dist/` and its file names, and sharing code
  would have meant changing a script that pull requests depend on. Each file
  points at the other. At a stable tag that is the latest release the script also
  checks `releases/latest/download/checksums.txt` and `teardown pin --latest`.
  The homebrew-tap check is manual (CONTRIBUTING.md).
- A separate `tag` job reads and validates the tag once; the matrix jobs take it
  from its outputs. Runs for one tag are serialised, not cancelled.

**Strings step 6 changed** (goldens reviewed with #146; `<pin command>` is rendered
by `pinCommandFor` from the running version, as "The pin command" says): the last plan line of `teardown pin`, from "`worktree remove` does not
run this binary yet." to "`treerig remove` will run this binary instead of the
build you invoke."; the help text of `teardown` (which says a development build's `worktree remove`
refuses without a pin, a release build's removes with itself, either runs the
pinned binary when one exists, and `--dev-teardown` removes with the invoked
build) and of `teardown status` (which says what `worktree remove` would do); `docs/teardown-pin.md`,
the README's roadmap and safety text, `docs/worktrees.md`, `docs/glossary.md`,
`docs/troubleshooting.md`, `SECURITY.md`'s first in-scope item and `AGENTS.md`
("Running things safely"); the help text of `worktree remove` (adds
`--dev-teardown`); `status` gains the unindented line `remove: will run
this binary` (intact) or `remove: would refuse` (otherwise) after its
report, in the text form only (its exit codes are redefined by the rework below); and the removal
refusals, the two lines and the warning above appear, in the frozen
`worktree remove` goldens as the two lines (the stored binary's name scrubbed to
`DIGEST`) since those suites pin first. The same step changed the three `doctor`
goldens (`doctor --json`, `doctor with no checkout`, `doctor with hooks
configured`: the new `registry.teardown-pin` line, which is a warning on a machine
with no pin), the streams contract's expectation that a clean `doctor` says `No
checks failed (1 warning(s), 1 skipped)`, and added `OutputOptions.Version` so
`doctor` can compare the running build with the pin. The status goldens carry the
closing line, and their problem lines quote the re-pin command.

`sudo treerig worktree remove` refuses once a pin exists: the gate requires the pin
store to be owned by the effective user, which under `sudo` is root and not the
owner of the user's control home. Run it as yourself. (A release build with no pin
needs no pin store, so it does not meet this.)

**The usability rework** (decision 10) changed these strings and expectations
again: the development-build refusal is now a rule, worded as in the Refusal block
above ("this is a development build (…), which may carry a branch's code, and no
teardown binary is pinned. A development build removes only with a pinned one (a
release build needs none)."), and no release build meets it; `status` gains the
`will run this build (a release; no pin needed)` closing line, and its exit rule is
now that exit 0 means removal would run, so a release with no pin exits 0 and an
intact pin whose store the gate would refuse exits 1; `doctor` shows `registry.teardown-pin` as ok, "not
needed", for a release with no pin; and the end-user docs (README, getting started,
`docs/troubleshooting.md`, `docs/worktrees.md`, `docs/output-and-exit-codes.md`,
`docs/doctor.md`, `SECURITY.md`) drop the pin step for people who run releases.
