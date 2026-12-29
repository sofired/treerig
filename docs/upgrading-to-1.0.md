<!--
A pull request that changes what a user or a script sees adds its lines here in
the same pull request (CONTRIBUTING.md, "User-visible changes"): a row for a
moved command, a bullet in the section it belongs to, or a new section.
CHANGELOG.md links these headings and internal/style's link test fails on a
broken anchor, so rename a heading only together with its links. On a merge
conflict, keep both sides' lines.
-->

# Upgrading to 1.0

What changes for someone coming from treerig 0.1.x, and what to do instead.
1.0 isn't released yet: what this page describes is in builds from `main`, not
in 0.1.0, so change a script when you move it to such a build. The page grows
as each change lands, and until 1.0 anything on it can still change. It lists
what can break a script or a habit; the [changelog](../CHANGELOG.md) has a
line for each pull request that changed what you see.

## If you ran X, run Y

| If you ran | Run instead |
|---|---|
| `treerig worktree list` | `treerig list` |
| `treerig worktree list --all` | `treerig list --all` |
| `treerig worktree list --json` | `treerig list --json` |
| `treerig worktree remove` | `treerig remove` (alias `rm`), with the same exit codes and flags, except that `--label-namespace` is gone ([Flags](#flags)), and a `[y/N]` question in place of the typed hostname ([Confirmations](#confirmations); a 0.1.x teardown pin still asks for the hostname); it keeps the worktree's directory |
| `treerig index` | `treerig list --all`; add `--refresh` to rebuild the overview page (0.1.0's index page) |
| `treerig index --json` | `treerig list --all --json`; add `--refresh` to rebuild the overview page, as `index --json` did |
| `treerig urls` | `treerig status` |
| `treerig urls --json` | `treerig status --json` |

Each old command stays for one release as a hidden stub. It prints, for
example, `[treerig] ERROR: 'treerig urls' is now 'treerig status'.` on stderr,
nothing on stdout, and exits 1, with or without `--json`. A pipeline such as
`treerig urls --json | jq …` still exits 0 unless the shell has `set -o
pipefail`.

## Output

- An error caused by another error names what failed on its first line and
  gives the cause once, whole, on the `caused by:` line under it, not also in
  the first line cut short (`teardown pin` saving the pin, reading the pin, the
  locking test). `doctor`'s teardown-pin check puts the cause first:
  `could not be read (permission denied): …`.
- Plain notices lose the `[treerig]` prefix (`Stopping
  feature-login.acme.localhost.`). Errors, warnings and the detail lines `-v`
  adds keep it (`[treerig] ERROR: …`, or `[trig] ERROR: …` when run as `trig`). A
  script that matched `[treerig]` on stderr matches `[treerig] ERROR:` or
  `[treerig] WARNING:` instead.
- `up`, `dev`, `down`, `router down`, `shared up`, `remove` and
  `worktree rename` no longer print Docker Compose's own progress: pass `-v` to
  see it, on stderr ([Verbose output](output-and-exit-codes.md#verbose-output)).
  A failure still quotes the last 50 lines of it.
- Every hook's output goes to stderr, whichever stream the hook wrote it on,
  and `backup` prints the bundle's path, alone, on stdout, so `dir=$(treerig
  backup)` gets the path. A script that read a hook's output from stdout adds
  `2>&1` ([Hooks](hooks.md#output-and-exit-codes)).
- `status` prints a header line, then each service with its state and URL.
  `list` prints WORKTREE, STATE, URL and DIRECTORY columns (REPOSITORY too, with
  `--all`) where `worktree list` printed HOST, STATE, BRANCH and ROOT. A script
  that cut these columns reads `--json` instead.
- The last line of `teardown status` reads `remove: will run this binary`,
  `remove: would refuse` or `remove: will run this build (a release; no pin
  needed)`, not `worktree remove: …`. A script that matched the old text matches
  `remove:` instead.
- `up`, `dev` and `route add` pause before printing, usually about two seconds,
  about ten when a route never loads, until the router answers for each new
  route. Stdout, the table and the exit codes are unchanged. A service that
  isn't answering yet, or a route that never loads, is still printed, with a
  note on stderr, and `route add` keeps the route and exits 0
  ([Routing](routing.md#waiting-for-the-router)).
- `down` in a worktree with nothing running says `<host> is not running.
  Nothing to stop.`; it says `<host> is down.` only when it stopped something.
- A closed stdout or stderr (`treerig up 2>&1 | head -5`) no longer ends a
  command partway through its work: output is dropped, the command finishes
  with its own exit status, and a `dev` session ends with exit 0. Nothing to
  change in a script ([Closed output](output-and-exit-codes.md#closed-output)).

## State words

One set of [state words](state-words.md) replaces the three vocabularies of
0.1.0, in text and in JSON. A worktree is `running`, `starting`, `partly
running`, `failed`, `stopped`, `not started`, `removing`, `directory missing` or
`unknown`; JSON writes the same words with underscores (`partly_running`). The
[Older builds](state-words.md#older-builds) table maps each old word to its new
one.

## JSON

[Machine-readable output](json-output.md) lists every change. These break a
script:

- `worktree list --json` printed an array and `index --json` an object; both
  are now `list --json` (`list --all --json` for every repository), one object
  with `index`'s `entries[].status` renamed `entries[].state`, `current`, `urls`
  and `router` added, and the entries in the overview's order; `worktree list`'s
  rows are its `entries`, without `labelNamespace`. `list --json` doesn't rebuild the overview page; `--refresh` does.
- A worktree's `state` was `ready`, `pending` or `missing`; it is one of the
  [state words](#state-words). In `index`'s entries, `partial` is
  `partly_running` and `missing` is `directory_missing`.
- A service's `state` `absent` is `not_created`; a running service with
  `detail` `unhealthy` is `unhealthy`; a restarting one is `restarting`, not
  `starting`; an exited one has `exitCode`.
- An `unknown` service's `detail` is Docker's own word for the state, or one of
  treerig's own strings: `exited 137, cause not read` or `exited` (Compose gave
  no exit code).
- `doctor` reports a worktree whose identity marker cannot be read as one
  `unknown` line, where the missing-worktrees check failed as a whole.
- `status --json` gains a top-level `state` and `hint`, and each of its
  `services` has the `url` `urls --json` printed, while it would load.

## Confirmations

`remove`, `shared down --volumes` and `teardown pin` no longer ask you to type a
hostname or a phrase. They print the plan and ask one question whose default is
no, such as `Remove feature-login.acme.localhost? [y/N]`.

- Only `y` or `yes`, in any case, followed by Enter goes ahead. Anything else,
  an empty answer or the end of input included, prints
  `Cancelled; nothing changed.` and exits 1, where a wrong phrase printed
  `[treerig] ERROR: Confirmation did not match; operation cancelled.`. Ctrl-C at
  the question ends the command by SIGINT, as anywhere else (130 in a shell),
  and prints no notice.
- What you typed before the question appeared never answers it: treerig
  discards unread terminal input first.
- A question needs stdin and stderr to be terminals and `CI` to be unset: any
  non-empty value, `false` and `0` included, counts as set (as for
  `--progress`), an empty one as unset. Otherwise the command refuses and says
  what to pass:
  `Cannot ask for confirmation without a terminal. Pass --yes to remove
  feature-login.acme.localhost.` replaces `Interactive confirmation required:
  "feature-login.acme.localhost".`, and `Cannot ask for confirmation: CI is
  set. Pass --yes to …` is new, so a script that ran on a terminal with `CI`
  set passes `--yes`. Piping `y` into the command never confirms.
- `--yes` still skips the question and now prints the plan on stderr first, as a
  record, so a script's stderr gains those lines.
- With a [teardown pin](#teardown-pin), the pinned build asks. A 0.1.x pin still
  asks for the typed hostname, ignores `CI` and prints no plan under `--yes`:
  pin a current release, or pass `--yes`.

## Exit codes

- `list` exits 1 when Docker doesn't answer, after printing its document with
  `unknown` states; `worktree list` and `index` exited 0. `status` already
  exited 1 then, and now prints its document first.
- `down` in a worktree that isn't registered exits 0 (`This worktree is not
  registered. Nothing to stop.`); it exited 1. While it checks what is left of
  a worktree it gives up with exit 124 when Docker doesn't answer within 30
  seconds, where it waited without a limit ([Output and exit
  codes](output-and-exit-codes.md)).

## Flags

- `--config` is accepted only by a command that reads a `treerig.toml`.
  Elsewhere it is refused, with exit 1 (`'treerig router down' reads no
  treerig.toml, so it does not take --config.`), where it used to be ignored
  (`init` refused it already).
- A `--config` naming a file that isn't there is an error for every command;
  `shared down` and `worktree unlock --shared` used to warn and carry on.
- A `treerig.toml`, found or named with `--config`, must be a regular file of
  at most 1 MiB, so `--config <(…)` is refused. `list`, `status <worktree>`,
  `shared down`, `remove <worktree>` and `worktree unlock` warn about
  such a file and go on without it (`status <worktree>` still reads the named
  worktree's own `treerig.toml`).
- The `treerig.toml` a command finds is the one of the repository you run it
  in. See [Where `treerig.toml` is found](#where-treerigtoml-is-found).
- `-V` and `--version` work before a command (`treerig -V`, `treerig -vV`);
  after a command they are an error.
- `remove` takes no `--label-namespace`. It reads the Docker label namespace
  from the worktree's registration, then from its index card, then, when you
  run it from inside the repository that created the worktree, from its
  `treerig.toml`, and never from the resources it is about to delete; the
  namespace only picks the label key, and the identity labels must still match
  in full. When none of them has it, nothing is removed and the error says to
  run `treerig remove <slug>` from inside that repository. A script that passed
  `--label-namespace` gets `unknown flag: --label-namespace` and exit 1.
  `shared down` keeps its flag.

## Where `treerig.toml` is found

A command that reads a `treerig.toml` looked for one in the working directory
and every directory above it, as far as the root of the file system. It now
stops at the root of the repository it runs in: the nearest directory with a
`.git` entry, a directory or a file, so a linked worktree and a submodule stop
at their own root. Each directory is checked for a `treerig.toml` before the
stop, so the file at the repository root is found from any directory below it.
Git is not asked, so `GIT_DIR` and `GIT_CEILING_DIRECTORIES` change nothing,
and the file must be a regular file.

- A `treerig.toml` in a directory above several repositories is no longer
  found. Give each repository its own file (`treerig init` at its root), or
  pass `--config <path>`.
- A nested repository (a vendored clone, a submodule) or a linked worktree
  stops the walk, even when an outer repository's root holds the file, so it
  no longer uses an outer project's file. It gets `No treerig.toml
  in this repository. Run 'treerig init' at its root, or pass --config
  <path>.`
- Outside any repository nothing is found, so `config validate` and `config
  show` need `--config` there. Commands that already work without a
  `treerig.toml` (`list`, `worktree unlock`, `remove <worktree>`)
  are unaffected.
- A source tree with no `.git` (a tarball, a `git archive`, a container mount)
  now finds nothing, even with a `treerig.toml`: run `git init` in it, or pass
  `--config`.
- A bare repository has no `.git` entry, so it counts as no repository unless
  a directory above it has one.
- A directory named `treerig.toml` is skipped, not an error.
- The error no longer repeats the working directory, and no longer points at
  the annotated example file (`treerig.example.toml`, also at
  <https://github.com/sofired/treerig/blob/main/treerig.example.toml>).
- A working directory reached through a symbolic link is judged by where it
  leads, so a `treerig.toml` that treerig finds is reported, and its directory
  passed to hooks (`TREERIG_ROOT`), by its physical path, not the link's
  spelling. A path given with `--config` is used as given: made absolute and
  cleaned, but its symbolic links are not resolved.

## Teardown pin

If you pinned a 0.1.x release ([Teardown pin](teardown-pin.md)), `worktree
remove` runs that release, which behaves as 0.1.0 does: its own output and its
own confirmation. treerig resolves the worktree you name for it, and for a
registered worktree passes it the `treerig.toml` it reads first. Pin a newer
release once there is one.

`remove` now asks the pinned binary which removal contract it speaks
before it runs it, and refuses, removing nothing, a pin that answers a newer
contract than this treerig knows (update treerig, or pin an older release), one
that does not answer within 30 seconds and one whose answer treerig does not
recognise (pin it again). A pin that speaks the contract takes no `--domain`:
with it `remove` refuses before running the pin. Name the worktree by its UUID
or host instead. For a pin newer than treerig, update treerig or
pin a release this build knows: `treerig teardown pin --release <version>`.

A 0.1.x pin, which cannot answer, is no longer given your arguments as they
stand. `remove` finds the worktree itself (the one you named by slug,
UUID, host or path, or the one you are in), changes into its repository's main
worktree, and runs the pin there as `worktree remove <uuid>` with
`--config <that worktree's treerig.toml>` (or the `--config` you gave), `--yes`
only if you passed it (otherwise the pin asks as before). The pin finds the
label namespace itself, from the registration, the index card and that
`treerig.toml`. `-v` and `--progress` are never passed;
`--domain` is used to find a registered worktree and passed on only for an
unregistered one. It refuses, removing nothing, when the name is ambiguous or
the registry cannot be read, or when it cannot find the main worktree or a
`treerig.toml` there and you gave no `--config`: pass `--config <file>`, or pin
a newer release. A worktree this machine has not registered is named to the pin
by the text you gave, with your `--domain`, `--config` and `--yes`, from where
you ran it; the pin reports its own error,
`not registered` or `No treerig.toml found`, and removes nothing. The old "may
need a `treerig.toml`" sentence is gone.

## Git

treerig needs Git 2.36 or newer, as 0.1.0 did, and `doctor` checks it: treerig
reads `git worktree list --porcelain -z`, and Git added `-z` in 2.36. Ubuntu 22.04's own Git is 2.34:
[Git version](platforms.md#git-version) says how to get a newer one.

treerig's own Git reads no longer inherit `GIT_DIR`, `GIT_WORK_TREE` or the
other `GIT_*` variables, except those that say where your Git configuration
lives (`GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`, `GIT_CONFIG_NOSYSTEM`) and how
far up Git looks for a repository (`GIT_CEILING_DIRECTORIES`,
`GIT_DISCOVERY_ACROSS_FILESYSTEM`). Run treerig from inside the worktree, or
name the worktree, rather than pointing Git at it with `GIT_DIR`.

## Docker Compose

`doctor` now requires Docker Compose 2.24.6 or newer. If `doctor` says Compose
is too old, update it; `docker compose version` shows what you have.

## Backup and restore

`backup` without a directory writes under the treerig root, in
`backups/<worktree UUID>/<timestamp>`, with a manifest beside it, and `remove`
keeps it. Bundles a 0.1.x `backup` wrote under a worktree's home are still
deleted by `remove`: copy one out first if you want it. The store follows
`TREERIG_HOME`, not `TREERIG_CONTROL_HOME`, and a symbolic link at `backups/` is
refused; to keep bundles elsewhere, pass `backup` a directory (one inside a
worktree's home is deleted with it by `remove`). Nothing deletes a bundle in the
default store, `backups/<worktree UUID>/`: remove its `backups/<worktree UUID>/<timestamp>`
directory and its manifest ([Hooks](hooks.md#the-bundle-directory)). `restore`
of a bundle outside the store, such as one 0.1.x wrote under a worktree's home,
prints no manifest notice.

## The treerig root

treerig refuses a treerig root (`TREERIG_HOME`, `~/.treerig` by default) that
exists and is owned by another user, or that its group or others can write,
whether or not it has the sticky bit. It refuses the root's `settings.toml` too
when another user owns it, its group or others can write it, or it is a symbolic
link or not a regular file. The refusal says what is wrong and what to do. The
root is checked before treerig reads or writes anything under it; `settings.toml`
is checked when treerig reads it.

- A root you created under a umask of 002 is `0775` and is refused: run `chmod
  go-w ~/.treerig` (or the path you set), or point `TREERIG_HOME` elsewhere. A
  `settings.toml` you wrote under it is `0664`: check that it says only what you
  wrote, then run `chmod go-w` on it too.
- A root owned by root, after an earlier `sudo treerig` run, or by another
  user: point `TREERIG_HOME` at a directory you own; a new root starts empty. Do
  not change the old root's owner to yourself: that makes all it holds yours, a
  teardown pin among them, without checking any of it. Running treerig through
  `sudo` as root with your `HOME` is refused the other way round: run it as
  yourself.
- A shared directory such as `/tmp`, which anyone can write, is refused as a
  root: point `TREERIG_HOME` at a private directory of your own inside it, which
  treerig creates owner-only.
- A `settings.toml` that is a symbolic link, such as one a dotfiles tool
  manages, is refused: keep a regular copy in the root instead.
- A root that does not exist yet is accepted, and treerig creates it owner-only.

See [Settings](settings.md), [Troubleshooting](troubleshooting.md#a-treerig-root-or-settingstoml-is-not-private-to-you)
and [Trust model](trust-model.md).

## Stored state

Nothing 0.1.0 stored needs migrating. Builds from `main` also write a removal
marker while `remove` runs; a 0.1.x pin writes none, which is harmless
([Older builds](state-words.md#older-builds)).

The index card records every service the Compose file declares, not only the
routed ones, as of the last `up`. A card 0.1.0 wrote is read as it is until the
next `up` rewrites it. Once `up` has written a card in the new format, `status`
and `list` agree on such a service as of that `up`: the card is a snapshot, so a
service added to the Compose file since then is in `status` and not yet in
`list`. A project that declares more than 256 services, or whose service names
would make the card larger than 128 KiB, gets a card in 0.1.0's format instead,
with the routed services only, and a warning from `up`, so `list` keeps missing
such a service. A card still larger than 128 KiB without its service names is
refused, and `up` fails with the cause.

Going back to 0.1.x: on a worktree 0.1.0 brought up and a build from `main`
then brought up, 0.1.0 does not read a card in the new format, so its
`treerig index` lists the worktree without its service links until 0.1.0's own
next `up`, and a `worktree rename` it runs leaves the card's URLs on the old
host. Its `status`,
`down` and `worktree remove` run. 0.1.0's `worktree remove` does its own
removal unless a teardown pin is set (see [Teardown pin](#teardown-pin)).
