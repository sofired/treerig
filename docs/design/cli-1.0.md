# The command line for 1.0

**Status.** Decided by the owner on 2026-10-23 and being built, in the order
of work, tracked in #220. Built so far: steps 2 to 9 (#221 to #226, #228,
#229, and the overview rename, #254); the rest is in waves (see [Order of
work](#order-of-work)).

**Basis.** Two usability reviews of v0.1.0, by a CLI interface designer and a
usability specialist, each run against a live stack on a release build in
October 2026, and a terminal-UI evaluation with working prototypes. Their
reports are not in the repository; [What the reviews
found](#what-the-reviews-found)
keeps what they observed.

Nothing in the command line is frozen before 1.0, so this design renames and
removes commands and changes output and exit codes where that gives a better
experience. [What changes for existing users](#what-changes-for-existing-users)
lists every break for the release notes.

**Reading guide.** For the shape: the principles, the command set and [Owner
decisions](#owner-decisions). For building it: everything, then [Order of
work](#order-of-work).

**Terms.** [Words](#words) sets the words users see: *worktree*, *directory*
and *environment*. This note uses them the same way; *slug* is a worktree's
short name (`feature-x`) and *host* its hostname (`feature-x.myapp.localhost`).
Other terms are as in the [glossary](../glossary.md). `trig` is the same
program as `treerig`; everything here applies to it. treerig runs on Linux and
macOS only, so TTY and signal handling are Unix-only.

## What the reviews found

Each was observed on a live stack.

1. **A failed `up` hides its cause.** A crashing service produces a
   600-character `Command failed (docker compose --project-name treerig-d6d8...
   up --detach --build ...)` line and the Compose transcript, twice. The useful
   line, `container treerig-d6d8...-worker-1 exited (3)`, is in the middle and
   names the container by a hash. The service's own output (`FATAL db refused`)
   never appears. Afterwards `doctor` says `No checks failed` and exits 0.
2. **`doctor` reports configuration, not whether the worktree runs.** It
   already probes every route through a running router, but it doesn't check
   whether this worktree's services are running, and it reports a stopped
   router as `ok router  not running`, so a crashed service or a stopped router
   passes. A healthy run is 38 to 45 lines, mostly internals (`treerig root`,
   `control home`, `router state`, `router bind`, every `hook file resolves to
   ...`), with the verdict last, on stderr.
3. **URLs are printed when nothing answers them.** With the router stopped,
   `status` says `running` and `urls` prints URLs that return nothing.
4. **Worktree names don't line up.** `worktree list` shows the host and the
   removal prompt asks for it, but `worktree remove <host>` fails with `No
   worktree is registered as <host>`. A slug used in two repositories (`main`)
   is refused as ambiguous even inside one of them.
5. **Removing a worktree is two steps and says so nowhere.** The directory stays
   after `worktree remove`. Without a terminal it fails with `Interactive
   confirmation required: "<host>".` and doesn't mention `--yes`.
6. **Three vocabularies for "is it running".** `worktree list` says `ready` for
   a worktree that is down and `pending` for one whose first `up` failed;
   `status` says `running`, `stopped` or `absent`; the index says `[Running]` or
   `[Stopped]`. `status` has no URLs and `urls` has no state.
7. **The first screen is a flat list of 19 entries.** `up` and `status` sit
   beside `teardown`, `router`, `index` and `completion`; several one-line
   descriptions are paragraphs; the synopsis is jargon. Users' first guesses
   (`list`, `ls`, `ps`, `stop`, `rm`, `rename`, `open`, `logs`) are unknown
   commands.
8. **Commands that span the machine need a repository.** Outside one,
   `worktree list --all` and `index` fail with `No treerig.toml found ...`.
9. **Internals leak into normal output.** `config validate` prints the control
   home; `worktree remove` ends `registration, identity marker.` and, with a
   pin, prints the pinned binary's digest path; `shared down` names containers
   by hash; a second `down` prints Compose's `level=warning msg="Warning: No
   resource found to remove ..."`.
10. **Smaller traps.** `backup` with no directory writes into the worktree's
    home, which `worktree remove` deletes. `worktree rename` refuses while
    services run. `route add` prints `Routed` about two seconds before the route
    answers. A `[commands]` entry with `$VAR` in it passes `$VAR` literally. `up`
    with no services configured prints `is up` and no URL.

## Principles

1. **Daily verbs are short, top level, and act on the worktree you are in.**
   Nouns (`shared`, `route`, `router`, `config`, `teardown`) manage those things.
2. **One word, one meaning.** `list` and `remove` everywhere, with `ls` and
   `rm` as their short forms everywhere, because those are what users typed
   first. One set of state words in every command, on the index page and in
   `--json`.
3. **A worktree is named the way treerig printed it**: UUID, host, path or slug.
4. **Quiet by default.** treerig says what happened in its own words. Compose's
   transcript, paths under the control home, IDs, digests and labels appear
   with `-v`, or when they are the evidence for a failure.
5. **A failure says what broke, shows the evidence, and gives the next step.**
   The evidence is the failing thing's own output, never the command treerig ran.
6. **Never show a URL that treerig knows does not answer without saying so.**
7. **stdout is the result, stderr is the conversation** (see
   [Streams](#streams)). `--json` is the machine contract.
8. **Contributor and recovery commands stay off the first screen**, and the
   errors that need them name them.

## Words

A treerig worktree and a Git worktree are one-to-one: `git worktree add`
creates one, and treerig gives it a slug, a URL and services of its own. So the
CLI keeps Git's word, and uses three words everywhere a user sees them:

| Word | Means | Examples |
|---|---|---|
| **worktree** | The whole thing: what `list` shows and `remove` removes | `remove feature-x`, `list` |
| **directory** | The worktree's files on disk, which Git created | `directory missing`, `--keep-directory`, the DIRECTORY column |
| **environment** | What treerig adds: containers, networks, volumes, data and the URL | `down` stops the environment; `remove --keep-directory` removes the environment and keeps the directory |

*Checkout* is phased out, in user-facing text and internally: in Git it
usually means switching branches, treerig used it inconsistently (the "checkout
index", `doctor`'s "Git no longer lists its checkout"), and the usability review
found users don't need it. A word kept in code and design notes leaks back out
through the messages, docs and JSON written from them, so it goes everywhere
by 1.0. It is not contained (about 1,180 lines in 172 Go files, 223 string
literals, 31 goldens and 25 docs pages), and most of the user-visible uses are
output this design rewrites anyway, so the order is:

- From now on, new code, tests, docs and design notes don't use it, and each
  pull request in the order of work removes it from the strings, docs and
  goldens it rewrites. Two renames land with the steps that rework them: the
  `checkout.*` doctor check IDs become `worktree.*` (#215), and
  `internal/checkoutindex` and `docs/checkout-index.md` became
  `internal/overview` and `docs/overview.md` (#254).
- Once the redesign has landed, a few pull requests landed back to back
  remove what is left (identifiers, comments, test names, docs), before 1.0;
  one would be past the size limit. The first adds a test in `internal/style`
  that fails on the word anywhere in the repository, with the paths not yet
  swept on its allow-list; each later one sweeps an area and takes it off the
  list, so the word can't come back in between. In the end the allow-list is
  explicit and short: Git's own commands (`git checkout`, `actions/checkout`);
  design notes under `docs/design/`, which keep their history; release notes;
  the sentences in CONTRIBUTING.md and AGENTS.md that state this rule; and the
  test's own file.

No storage name or JSON key uses the word, so none of this needs a migration.
The page at
`http://treerig.localhost` is *the overview*. *Control home*, *registration*,
*identity marker*, *label namespace* and *pin* stay out of default output too
(principle 4); where an error needs one, it says what it is. The
[glossary](../glossary.md) and the user docs follow these words in the pull
requests that change each behaviour.

## The command set

| Command | What it does | Replaces | Answers |
|---|---|---|---|
| `init` | Write a starter `treerig.toml`, validate it, say what to do next | `init` | 10 |
| `up [service...] [-f]` | Start this worktree and print its URLs; `-f` then follows its logs | `up`, `dev` | 1, 3 |
| `status [worktree] [--json]` | Services, their state and URLs, and the router's state | `status`, `urls` | 3, 6 |
| `logs [service...] [-f]` | Show service logs; `-f` follows | new | 1 |
| `open [service]` | Open a service's URL in the browser | new | 7 |
| `down [worktree]` | Stop a worktree's environment; data is kept | `down` | 9 |
| `list` (`ls`) `[--all [--refresh]] [--json]` | Worktrees with their state and URL; every repository's outside one | `worktree list`, `index` (text) | 6, 8 |
| `remove` (`rm`) `[worktree] [--yes] [--keep-directory]` | Remove a worktree: its environment and its directory | `worktree remove` | 4, 5 |
| `remove --gone [--all]` | Remove the worktrees whose directory Git says is gone | new | 5 |
| `rename <new-slug>` | Change this worktree's name and URL, and restart it if it runs | `worktree rename` | 10 |
| `run <name> [-- args]` | Run a command declared in `treerig.toml` | `run` | |
| `backup [dir]`, `restore <dir>` | Run the backup or restore hook | same | 10 |
| `route add\|list\|remove` | Route a process on your machine through a worktree URL | `route add\|ls\|rm` | 10 |
| `doctor [--json]` | Does this machine and this worktree work, and if not, why | `doctor`, `router status` | 1, 2 |
| `shared up\|down\|status` | Shared services | same | |
| `router down` | Stop the shared router, to free its port | `router down` | |
| `unlock [worktree] [--router\|--registry\|--shared\|--list]` | Clear a lock left by a crashed command | `worktree unlock` | |
| `config validate\|show\|schema` | Check the file without Docker; print it; print its JSON Schema | same | 9 |
| `teardown pin\|status` | Pin a verified build for removal; show what removal will run | same | |
| `completion <shell>` | A shell completion script | same | |

`-v` (`--verbose`) is accepted by every command (see [Verbose
output](#verbose-output)).
`--json` is accepted by `status`, `list`, `doctor`, `shared status`, `route
list` and `teardown status`.

### Removed, and where each job goes

- **`dev`** becomes `up -f` (see [`up -f`](#up--f)).
- **`urls`** goes into `status`, whose stdout is the service table with URLs;
  scripts read `status --json`.
- **`index`** goes into `list --all` (text and JSON, including the shared
  services' web UIs and the Docker error fields `index --json` carries today).
  The overview page at `http://treerig.localhost` stays; `up`, `down`,
  `remove` and `rename` keep refreshing it, `doctor` reports a stale page, and
  `list --all --refresh`
  rebuilds it.
- **`worktree list|remove|rename|unlock`** become `list`, `remove`, `rename` and
  `unlock`. `unlock` is not a worktree verb: it also clears the registry's, the
  router's and a repository's shared-services locks.
- **`router up`** goes into `up`, which already starts the router. **`router
  status`** goes into `doctor` and `status`.
- **`--domain`** (on `remove` and `unlock`) goes: the host names the domain.
- **`--label-namespace` on `remove`** goes: removal reads the namespace from the
  registration, then the index card, then the target repository's
  `treerig.toml`, and never from the resources it is about to delete. The
  namespace only selects the label key; the identity labels must still match in
  full. If none has it, the error says to run `treerig remove` from inside
  the repository that created the worktree. `shared down` keeps the flag,
  hidden, until the shared stack's state records its namespace (a
  [state.md](state.md) format change).

For one release, each removed command is a hidden stub that prints its
replacement (`'treerig urls' is now 'treerig status'.`) and exits 1, as an
unknown command does. Stubs disable flag parsing, so `index --json` gets the
pointer and not a flag error. They go in the next release.

`ps`, `stop` and `start` are not aliases, since each would be a second word for
one meaning; an unknown command suggests the right one: `Unknown command
'stop'. Did you mean 'down'?`

Restarting one service and running a shell in a container stay with Docker
Compose; `status -v` prints the Compose project name to use.

## The first screen

```
Give every Git worktree its own services, data and URL.

Usage: treerig <command> [flags]

Start here
  init        Write treerig.toml for this repository
  up          Start this worktree and print its URLs
  open        Open a service in your browser

Day to day
  status      What is running here, and its URLs
  logs        Show service logs (-f to follow)
  down        Stop this worktree's environment; data is kept
  list        List worktrees, with their state and URLs
  remove      Remove a worktree: its environment and directory
  rename      Change this worktree's name and URL

Project tasks
  run         Run a command from treerig.toml
  backup      Back up this worktree's data
  restore     Restore a backup into this worktree
  route       Route a process on your machine through this worktree's URL

Problems
  doctor      Check that your machine and this worktree work

Flags:
  -h, --help       Show help
  -v, --verbose    Show what treerig runs, and every detail
      --progress   'plain' prints one line per change and never redraws
  -V, --version    Print the version

Run 'treerig help --all' for shared services, the router, locks, configuration,
the teardown pin and completion. Docs: https://github.com/sofired/treerig/tree/main/docs
```

`help --all` adds:

```
More
  shared      Run services once per repository and share them across worktrees
  router      Stop the shared router, to free its port
  unlock      Clear a lock left by a crashed command
  config      Check the configuration, print it, or print its JSON Schema
  teardown    Pin the build that removes worktrees, and show what removal runs
  completion  Print a shell completion script
```

The docs URL comes from `internal/brand`. `internal/cli/help.go` renders help
by hand and ignores cobra's groups, so it learns groups (`cmd.Groups()` and each
command's `GroupID`) and `--all`. `--config` stops being a root persistent flag
and is added to each command that reads `treerig.toml`, so help, completion and
`init`'s refusal all follow from where it is declared. `-V` is on the root only.
A command that reads no `treerig.toml` refuses `--config` and says why (`'treerig
router status' reads no treerig.toml, so it does not take --config.`). Written
before the command's name, `--config` still reaches a command that takes it
(cobra skips the flag it does not know while it finds the command), but it is
refused when that command takes none.

## Naming a worktree

Wherever a worktree is an argument (`status`, `down`, `remove`, `unlock`):

The forms cannot be confused with each other, so the order does not change an
answer:

- **A UUID** (the 36-character form) names that worktree. Every recovery command
  treerig prints uses it.
- **A host** names the registered worktree with exactly that host (compared
  without regard to case).
- **A path** is an argument written as one: it is `.` or `..`, or it starts
  with `/`, `./`, `../` or `~`. It resolves (after `EvalSymlinks`) to the
  worktree whose recorded root is its longest prefix, matched whole path
  component by whole path component, so `/repo/app2/src` never matches the
  root `/repo/app`, and a directory nested in another resolves to the inner
  one. The resolver's tests include sibling roots that share a prefix. A path
  inside a directory, not its root, is accepted only by `status`; a
  destructive verb asks for the root or another form. Roots are matched by file
  identity where the directory exists, so a case-insensitive filesystem's second
  spelling still finds it. A worktree whose index card is oversized or does not
  parse has no recorded root and is skipped, so a read-only caller's path inside
  its directory can resolve to an outer worktree; a destructive verb cannot be
  misled that way, since it accepts only a root. The resolver returns the
  recorded root with the worktree (`Resolved.Root`), so a caller that needs the
  directory (`status`, #203) does not read the card again.
  A record that cannot be read does not stop a path from naming the others when
  it could not be the one meant: a recorded directory that cannot be resolved
  (a parent it cannot enter) is skipped unless it is the path typed or a
  parent of that path. An index card that cannot be read has no known directory, so it
  could be the one meant, and the lookup fails and says to name the worktree by
  its host or its UUID.
- **Anything else is a slug**: this repository's first. Outside a repository,
  or for a slug this repository doesn't have, it must be unique on the machine;
  otherwise the error lists the matching hosts and UUIDs.

No argument means the worktree you are in. A bare word is never read as a
directory, so a directory called `feature-x` can't change what `treerig remove
feature-x` means. The resolver lives in `internal/registry`, and
completion uses the same one.

For a worktree of another repository, `status` and `down` read that
repository's `treerig.toml` and Compose file from its recorded root, and its
namespace from the registration. When its directory is missing they say so and
stop.

`remove`'s prompt always shows the worktree's slug and host, its repository
and its directory, so the answer is about one named worktree (see
[Confirmations](#confirmations)).

## State words

A worktree is in exactly one of these:

| Text | JSON | Meaning |
|---|---|---|
| `running` | `running` | At least one service runs, and every service that hasn't exited cleanly is running (and healthy, where it has a health check) |
| `starting` | `starting` | A running service's health check hasn't passed yet |
| `partly running` | `partly_running` | Some services run; at least one other has exited with an error, is restarting, is unhealthy, is stopped or was never created |
| `failed` | `failed` | No service runs, and at least one exited with an error, is restarting or is unhealthy |
| `stopped` | `stopped` | An `up` has finished before, and no service runs (after `down`, `docker compose stop` or a reboot, or every service exited cleanly); data is kept |
| `not started` | `not_started` | Registered, and no `up` has ever finished |
| `removing` | `removing` | A removal was interrupted; `treerig remove` finishes it |
| `directory missing` | `directory_missing` | Git, asked successfully, no longer has its directory (below) |
| `unknown` | `unknown` | Docker or Git didn't answer, so the state can't be told |

The first that applies wins: `removing`, `directory missing`, `unknown`,
`starting`, `failed`, `partly running`, `running`, `stopped`, `not started`.
Containers decide over history, so a first `up` that fails with one service
running is `partly running`, and one whose only service crashed is `failed`. A
service that exited with code 0, such as a one-shot `migrate` or `seed`, has
done its job: it counts as neither running nor failed, so `web` running beside
a finished `migrate` is `running`, and a worktree whose services all exited
cleanly is `stopped`. Every combination of service states maps to exactly one
worktree state, which the mapping test enumerates.
Whether an `up` has ever finished is what the registration records today as
`ready` against `pending`; `down` removes containers, so `stopped` can't depend
on them existing.

A service is `running`, `starting`, `unhealthy`, `restarting`, `exited`
(JSON adds `exitCode`), `stopped`, `not created` or `unknown`. A paused
container is `unknown` with `detail` `paused`, not `stopped`: its processes are
frozen and resume on an unpause, so calling it stopped would guess, and the
hint says to run `down`, then `up`. A paused shared container fails `up` and
`shared up` closed (decision 18 of `routing.md`), naming `docker unpause` and
`shared down`. A host route is
`listening` or `not listening`, from a TCP connect to its port on `127.0.0.1`
with a short budget.

- **Where it is computed.** A pure `Classify` function in `internal/worktree`
  maps plain inputs to these words. A new `internal/worktreestate` package
  gathers the inputs (the registration, `git worktree list`, and one `docker ps
  -a` per label namespace, as `internal/overview` does) and is what
  `status`, `list`, `doctor` and the index page call. Across worktrees the
  inputs come from `docker ps`'s `State` and the health suffix of its `Status`,
  parsed against a table of Docker's wordings; for one worktree (`status`,
  `doctor`, `up`) they come from `docker compose ps --all --format json`, which
  carries `ExitCode`.
- **`removing`** needs a marker written when removal starts: a stored-state
  change, made as [state.md](state.md) says. A removal by a 0.1.x pin writes
  none, so an interrupted one shows `not started` or `stopped`.
- **`directory missing` needs positive evidence**: Git ran against a reachable
  repository and lists the entry as prunable and not locked; the directory
  itself doesn't exist (Git also reports an existing directory as prunable when
  its administrative files are gone, and that one is `unknown`, not missing, as
  is a path that can't be checked); and the directory's parent exists, is not
  empty, and is not a mount point or below one that the mount table
  (`/proc/self/mountinfo` on Linux, `getmntinfo` on macOS)
  doesn't list as mounted. An unmounted volume's mount point is an ordinary
  empty directory, so emptiness is the signal. Otherwise the state is
  `unknown`, with a hint that names the cause: `Its parent directory is
  missing or empty: is the volume mounted?` when the parent or mount check
  failed, `Git's records for it are damaged: 'git worktree repair' may fix
  them.` when the directory exists but Git calls it prunable, and `treerig
  couldn't check it: <the error>.` for a permission error or a Git failure.
  Git can't tell a directory moved without `git worktree move` from a
  deleted one; `remove --gone` shows each path so the user can run `git
  worktree repair` first.
  As built (#202): the mount table is read once per run, and "a mount point that
  the table doesn't list as mounted" is read as a parent that is, or is below, an
  automount placeholder (an `autofs` entry), since a table of mounted filesystems
  can't list an unmounted one. A table that can't be read, or a platform with
  none, is `unknown`: `treerig couldn't check it: <the error>.` Two causes beside
  the three above get a hint of their own: `Git has it locked, so its directory
  may be on a drive that is not connected.` (a locked entry whose directory is
  absent) and `Git does not list it and no directory was recorded for it.` A
  worktree Git no longer lists at all is judged by the same checks on the
  directory the last `up` recorded, so one that `git worktree remove` or `prune`
  forgot reads `directory missing` when that directory's parent is intact, unless
  Git lists an entry whose identity could not be read or that has none and lives
  elsewhere: it might be this worktree, moved. A verdict carries whether it came
  from the entry with the worktree's own UUID or from the recorded directory
  alone, so `remove --gone` (#211) can require the first. `Git does not call it
  prunable (Git 2.31 or newer says so).` is the hint for an absent directory Git
  lists but does not call prunable. A mount table with a line treerig cannot
  read is treated as unreadable, not skipped. The looks at the disk (is the directory there, is its parent empty) share one
  5-second budget per `Gather` (and one per `Entries` call for the stats of the
  listed directories), not 5 seconds each: once it is spent, the rest read as
  could not check at once, so a hung network mount makes the states `unknown`,
  never missing, and never holds a command for much more than that. A parent
  directory shared by several worktrees is looked at once. A hint puts the cause
  first and leaves out the paths and command lines it came from, so a long path
  cannot cut it off. Hints carry the next step where
  there is one: a locked entry says `connect it, or run 'git worktree unlock'`,
  and an unlisted one `run 'treerig remove <slug>' if it is gone`.
- **Services and exits (as built).** A service is `stopped`, not `starting`,
  when its container is `created` (an `up` that failed to start it leaves it
  there for good). Exit 137 and 143 (SIGKILL, SIGTERM: `compose stop`, a reboot,
  a daemon restart) are `stopped`, not `exited`, unless Docker reports
  OOMKilled. 143 is always `stopped`. 137 is the one exit that needs Docker:
  every path (Compose's `ps` for `status`; `docker ps` for `list`
  and the overview, which now also prints the container ID) runs `docker
  inspect` on each container that exited 137, concurrently, eight at a time,
  under one shared deadline, and reads OOMKilled. If the inspect fails or the
  flag cannot be read, the service is `unknown` (`exited 137, cause not read`),
  never assumed to be a stop, so every command agrees. An exited container whose code Compose did not
  report is inspected for it; if that fails the worktree is `unknown`
  (`No exit code was reported for <service>, which exited.`). A Compose failure
  that is not Docker being unavailable is `Compose couldn't read this
  worktree: …`, not "Docker didn't answer".
- **The card records every declared service (as built).** `up` writes the
  card's `declared` list, every service name the Compose model declares, beside
  `services`, the routed ones with their URLs, which the overview and `list` read
  for links. `Compose.ServiceNames` is the one function that reads the names, for
  `status` and for `up`, so the two cannot differ about which services exist; it
  is one more `compose config` in every `up`, and when it fails `up` stops before
  any of the worktree's services start, with `status`'s wording ("Compose
  couldn't read this worktree: …"); the router and shared services, which start
  before the worktree's lock is taken, are left as they are. The card holds at
  most 256 names; a larger project, or one whose names would make the card
  larger than 128 KiB, gets a card of the previous version, with no list, and a
  warning, rather than a failed `up`. The state words read `declared`, or the routed services of a card
  without one. The card is a snapshot of the last `up`.
- **`list` as built** (#204) gives Docker about five seconds a label namespace,
  prints the cause once, and exits 1 when Docker did not answer, as `status`
  does; see [`list`](#list) for the rest.
- Every text word maps to one JSON value, pinned by one test.
- The overview page shows when it was generated, since it is refreshed only by
  `up`, `down`, `remove`, `rename` and `list --all --refresh`.

`ready`, `pending`, `absent`, `Partial` and `[Running]` go. `docs/state-words.md`
already says none of the three vocabularies was frozen before 1.0.

## Streams

- **stdout** carries only the result: the table of `status` and `list`, the
  `is running` line and URL table of `up`, `doctor`'s verdict and problems, the
  path `backup` wrote, `open`'s URL when there is no browser, every `--json`
  document, the output of `run`'s own command, and the logs of `logs` and `up
  -f`: a container's stdout on stdout and its stderr on stderr, as `dev` does
  today.
- **stderr** carries everything else: progress, prompts, notices, hints,
  footers, the router notice under `status`, and the output of every hook
  (`up`'s `prepare` and `seed`, `backup`, `restore`, `verify`), so `dir=$(treerig
  backup)` gets only the path.
- Errors and warnings keep their prefix (`[treerig] ERROR:`, `[treerig]
  WARNING:`), and evidence and next steps follow as indented lines. Plain
  progress and notices lose the `[treerig]` prefix: they aren't errors, and the
  prefix made every line look like one.
- Message texts in this note are shown without the `[treerig] ERROR:` or
  `[treerig] WARNING:` prefix that every error and warning carries, except
  where a mock shows a whole run. Plain notices have no prefix, so they appear
  as printed.
- Commands in messages are in single quotes (`run 'treerig up' again`), and
  messages are ASCII: separators are commas.

## Rendering

A terminal-UI evaluation built the same `up` progress view, failure summary,
removal prompt and a dashboard twice: with Bubble Tea v2, bubbles, lipgloss and
huh, and with the standard library and `golang.org/x/sys`. The Charm build
added 2.6 MB to a 2.5 MB binary (+102%) and about 23 modules to treerig's 18;
off a terminal both needed the same hand-written line output; and huh's
accessible mode emitted colour under `NO_COLOR=1` and `TERM=dumb`. treerig 1.0
uses an in-repo renderer.

- **One decision, at the entry point.** `cmd/treerig` decides the mode from
  whether stderr is a terminal, `TERM`, `NO_COLOR`, `FORCE_COLOR`, `CI` and
  `--progress`, and passes it in. Library code never reads environment
  variables or
  probes the terminal. The colour rule is the existing `colourFor`.
- **Live mode**: stderr is a terminal, `TERM` isn't `dumb`, `CI` is unset and
  `--progress` isn't `plain`. Per-service lines are redrawn in place; the cursor
  is hidden and always restored, on exit, Ctrl-C and SIGTERM.
- **Plain mode**, everywhere else and with `--progress=plain`: one line per
  change (`worker: exited (code 3)`), plus a heartbeat (`still starting web,
  40s`) every 10 seconds, so CI and agents never see a silent minute. Every
  state is carried by words, never by colour alone. Agents that run treerig on
  a pseudo-terminal pass `--progress=plain`.
- **Prompts** need stdin and stderr to be terminals and `CI` to be unset;
  otherwise the command says why and to pass `--yes` (`Cannot ask for
  confirmation: CI is set. Pass --yes to remove feature-x.myapp.localhost.`, or
  `... without a terminal ...`).
- **Cooked mode only.** Nothing puts the terminal in raw mode, so Ctrl-C stays a
  SIGINT to the foreground process group and the signal handling and exit
  codes in [output-and-exit-codes.md](../output-and-exit-codes.md) hold.
- **The live view is torn down** before a hook runs and before `up -f` and
  `logs -f` stream, and their output passes through untouched.
- **A small `Progress` interface** where `commands` uses it, with the plain
  writer as the default and in every in-process test, so the goldens stay
  byte-exact; the live writer is tested through `internal/run/ptytest`. The
  live writer writes to stderr directly, never through `logger.Logger`, whose
  `text.Printable` filter would turn its control sequences into spaces; the
  logger is not widened. Untrusted text (service names, container output,
  branch names) goes through `text.Printable` before either writer.
- **The data source** for per-service progress is a poll of `docker compose ps
  --all --format json` while `up` runs, which works on every Compose treerig
  supports (2.24.6 and newer). The poll runs at most every 2 seconds, each call
  is bounded, a failed poll keeps the last state, and the poll stops when the
  `up` child exits and sets no deadline of its own (`up` has none, #14).
  Compose's `--progress json` is faster but its schema is unverified across
  versions; it can replace the poll later.
- **A full-screen dashboard** (`treerig ui`) is out of scope for 1.0. If one is
  added it is an optional command, it may use Bubble Tea, and it changes no
  other command's output.

## Verbose output

`-v` is a persistent flag stored on `Env` and passed to `backend.Options`, the
hooks runner, progress and the logger. It adds:

- Compose's transcript, as today's default prints it;
- each Docker and Compose command treerig runs, with treerig's own arguments
  only;
- paths under the control home and the treerig root, IDs and digests;
- for `doctor`, every check (today's full report).

It never prints environment variables, arguments after `--`, hook or `[commands]`
arguments, or `docker compose config` output, and it redacts `KEY=value` pairs
and URLs with userinfo, through one tested function in `internal/text`.
`TREERIG_DEBUG` stays, meaning only stack traces on errors.

As built (#205):

- **Quiet by default.** The backend, the router and the shared stack take
  `Options.Verbose`. Without it Compose's `up` and `down` are captured
  (`run.Transcript`), so nothing of the transcript is shown. With it the
  transcript goes to stderr, as Compose wrote it (both of Compose's streams; the
  old pass-through kept each on its own). `dev` and `up -f` are unchanged here:
  their followed logs keep their streams.
- **Evidence without `-v`.** A failure quotes the last 50 lines of the captured
  output in every branch (`run.Failure`: an exit, a timeout, a signal, an
  overflow), after a line saying how many were left out. `backend.UpError`
  carries the whole `run.Result` of a failed `compose up` for the failure
  summary (#206); the 20-line build ring buffer and the evidence budget are
  that issue's work. `run.Failure` is shared, so every caller now quotes a
  bounded tail (git, hooks and `compose config` included), which changes the
  text of a long failure; a tail is at most 50 lines, 500 bytes a line and 8
  KiB, and is not redacted, because diagnostics such as `COMPOSE_PROJECT_NAME`
  matter there. The heartbeat carries the last status line Compose wrote
  that was not hidden (`run.Spec.Observe`, `progress.Latest`), and only that
  shape: `Container web-1  Starting` and its like (resource kind, name, state),
  rebuilt from its parts. Any other line (a build step, a pull layer, a warning)
  can echo a command, a URL or a variable that `text.Redact` would not catch,
  and the heartbeat runs without `-v`, into CI logs, so it is left out. A hung or
  killed start still leaves the last resource it was working on.
- **The Docker command line.** With `-v` the command line wraps the runner in
  `docker.Traced`, which says each command `docker.Run` builds, through
  `logger.Detail`: `docker compose --project-name … down --remove-orphans`. A
  hook, a `[commands]` entry or `git` never goes through it, the line ends at a
  `--`, and the wrapper keeps the inner runner's `Quiesce`. Each argument is
  redacted before it is quoted (`text.RedactArguments`): the argument after
  `--password`, `--token` and the like, the value of a pair after `-e`, `--env`
  and `--build-arg`, the value of a `--flag=value` whose name looks like a secret,
  and then what `text.Redact` finds in it. `Console.Detail` runs `text.Redact`
  over any line it is given: the value of a `KEY=value` pair whose name is upper
  case or contains pass, pwd, secret, token, key, auth, cred, signature, bearer,
  private or jwt; an `Authorization` header; a bearer token; and the userinfo of
  a URL. A Docker filter such as `label=com.docker.compose.project=x` is not a
  pair it hides.
- **The logger.** `Logger.Detail` prints nothing unless `Console.SetVerbose` was
  called, which the command line does through `logger.Verbosity` for every
  command; `Recording` has a `Verbose` field for tests. A hook run with `-v`
  adds `The prepare hook exited 0 after 3s.`.
- **Hook output** is `TeeToStderr` for every stage; `hooks.OutputMode` is gone.
  `backup` writes the path of the bundle on stdout as it is, and refuses up
  front a directory whose path `text.Printable` would change.
- **`down`** asks Docker what is left first, before it unroutes the worktree or
  disconnects shared services, so a timeout changes nothing (`Compose.Leftover`: one listing of
  the project's containers with their states, one of its networks, under a
  deadline of its own; past it, `Docker didn't answer within 30s while checking
  what is left of <host>. Run 'treerig doctor' to see why.`, exit 124), and
  opens the `Stopping` phase only when something runs. Nothing left is `<host>
  is not running. Nothing to stop.` with no `compose down`; stopped containers
  or a network left are removed by `compose down` in a quiet phase, with no
  opening line but a heartbeat when slow (`-v` says so), and reported the same way; a running worktree is stopped as before. A
  worktree that is not registered is `This worktree is not registered.
  Nothing to stop.`, exit 0. `docker.IsNoResourceWarning` matches Compose's `No
  resource found to remove` line whole, in the logfmt form of Compose 2.2x and
  later and the plain form before, and `run.Spec.HideLine` keeps it off a shown
  transcript and out of a quoted failure.
- **`router down`** counts the worktrees that have a route file for a service
  (`router.RoutedWorktrees`). A route file can outlive a service stopped by
  hand, so it says `N worktrees were routed through it; their URLs don't load
  until you run 'treerig up' in each.` and never that they keep running; with no
  count it says so neutrally and `-v` says why. No router running is `The router
  is not running. Nothing to stop.`, and `compose down` still runs. `up` and
  `router up` wrap the start of a router that was not running in `Starting the
  router.` with the heartbeat.
- **`shared down`** says `Stopping <service>.`; the prompt of `shared down
  --volumes` still lists the containers and volumes it removes by name, since
  that list is the proof of what goes. The empty case drops the label namespace
  from its default line (`-v` names it).
- **Progress.** `progress.Progress` has one method, `Phase(PhaseSpec, action)`;
  `PhaseSpec` has `Verb`, `What`, `Passthrough` (a hook: its output owns the
  terminal), `Quiet` (no opening line, the heartbeat only: `down` removing what
  is left of a stopped worktree) and `Note`. `progress.Plain` is the one writer: `Starting web for
  feature-x.` when it starts and `still starting web for feature-x, 40s: <note>`
  every ten seconds (the old `(Ns elapsed)` is gone), on a terminal too until the
  live view exists. The live writer (#208) still needs a poll source for
  per-service state, which arrives as another `PhaseSpec` field.
  `cli.decideProgress` is the one decision: plain for `--progress=plain`, `CI`, a
  stderr that is not a terminal and `TERM=dumb`; every mode builds the plain
  writer for now.
- **Not yet.** `-v` shows Docker and Compose commands only. The paths, IDs and
  digests other commands know, and `doctor`'s every check, wait for the commands
  that print them (#211, #215).
- **Marking treerig's own lines** (the note from #198's review) waits for the
  pull request that drops the `[treerig]` prefix: until then the prefix does the
  marking, and `Console.say` is the one place a marker would go.

## Command by command

### `up`

```
$ treerig up
Starting feature-x.myapp.localhost
  web            running
  worker         running
  mail (shared)  running

feature-x.myapp.localhost is running.
  web            http://feature-x.myapp.localhost
  mail (shared)  http://mail.shared.myapp.localhost
```

The lines before the blank one are stderr; the rest is stdout, and its URLs are
plain. Before printing them, once the operation and registry locks are released,
`up` pauses, usually about two seconds, about ten when a route never loads,
until the router answers for the route of each service it started. It probes
them in parallel under one deadline, each request cut short after a couple of
seconds, at `127.0.0.1` with the route's `Host` header (never `localhost`), by
the rule `doctor`'s route probe uses: a 404 counts as the router's own only when
the target answers differently when asked directly. The 10 seconds are spent
only while the router answers 404 and the target answers differently; any other
answer ends the wait, and `doctor` keeps its own retry rule. `dev` waits the
same way and holds its development-session lock, which lasts the whole session,
while it does; `up` takes none.

A route that is loaded but whose service doesn't answer yet (the router answers
502, 503 or 504) is still printed, so stdout stays a stable table for scripts;
this is the one case principle 6 allows, and stderr adds `web isn't answering
yet: http://feature-x.myapp.localhost`. A route still not loaded when the 10
seconds end is printed too, with a warning on stderr; on Docker Desktop for
macOS it says to restart the router with `router down`, then `up`, elsewhere to
run `doctor`. Ctrl-C during the wait exits 130 with the locks already released,
after a refresh of the overview that takes five seconds at most. `route add`
waits the same way for its own route, keeps it when the wait ends, warns and
exits 0.

A worktree with no routed service prints `No service is routed: add a
[service.<name>] table to treerig.toml.` on stderr and no table.

A failed `up`:

```
$ treerig up
Starting crash.myapp.localhost
  web     running
  worker  exited (code 3)

[treerig] ERROR: crash.myapp.localhost did not start: worker exited with code 3.
  Last output from worker:
    connecting to db
    FATAL db refused
  web is running: http://crash.myapp.localhost
  Fix worker, then run 'treerig up' again.
  Full log: 'treerig logs worker'
```

Each kind of failure has its own evidence:

| Failure | Evidence |
|---|---|
| A service exits | its exit code and last 10 lines of output |
| A service is unhealthy, or still starting at Compose's wait timeout | its health check's last result and last 10 lines |
| A service keeps restarting | its restart count and last 10 lines |
| A dependency failed | the dependency's own evidence, as above |
| An image fails to build or pull | the last 20 lines of the build or pull output, kept in a ring buffer while `up` runs |
| A port is taken | the port and the service |
| A hook fails | the hook's output, already on stderr; its exit code is passed through (124 on timeout) |
| Docker doesn't answer | `Docker isn't answering. Start Docker, then run 'treerig up' again.` |

Evidence lines pass through `text.Printable`, are cut at 200 characters, go to
stderr only and never into `--json`. Collecting them (`ps --all` for exit codes,
`logs --no-log-prefix --tail N` per failed service) runs on a fresh context,
even after Ctrl-C, with a 10-second budget in all; past it, `up` says `Service
logs unavailable` and still reports the original failure. Logs can contain
secrets and treerig can't redact them;
[output-and-exit-codes.md](../output-and-exit-codes.md) says so. `up` exits 1,
or with the hook's own code. `-v` adds Compose's transcript and the command.

### `up -f`

`up -f` (`--follow`) is `dev`: `up`, then follow the services' logs until
Ctrl-C. It is the same code path as `up`, and keeps `dev`'s lock model: the
operation lock during `up`'s work and the development-session lock for the whole
session, so `remove` and `rename` refuse while someone is attached and a second
`up -f` refuses ([locks.md](locks.md#the-development-session-dev-5)). A plain
`up` during a session still works. If `up` fails, nothing is followed. Ending
the session exits 130, 143 or 129 for SIGINT, SIGTERM or SIGHUP as `dev` does,
and a closed stdout (`up -f | head`) releases the lock too. The notice is
reworded: `Following the logs of feature-x. Press Ctrl-C to stop following;
the services keep running.`

`logs -f` takes no lock: it is a viewer. Compose's follower can keep waiting
after the containers are gone
([locks.md](locks.md#the-development-session-dev-5)),
so `logs -f` checks every 5 seconds and ends when the project has no containers
left.

### `status`

```
$ treerig status
feature-x.myapp.localhost   partly running
  SERVICE           STATE            URL
  web               running          http://feature-x.myapp.localhost
  worker            exited (code 3)  -
  app (host route)  listening        http://app.feature-x.myapp.localhost
  mail (shared)     running          http://mail.shared.myapp.localhost
```

`status` probes nothing over HTTP. A URL is shown when its service is running
and the router's container is up; with the router stopped the URL column is
`-` and stderr says `The router is stopped, so no URL loads. Run 'treerig up' to
start it.` `status --json` is always printed, and carries each service's `url`
and `state`, the router's state (`running`, `stopped` or `unknown`) and, when
Docker didn't answer, `dockerError`; scripts that read `urls` read it instead.
`status` exits 0 whatever the state, since it reports and `doctor` is the check
that fails, and 1 when it couldn't read the worktree: Docker didn't answer,
Compose couldn't read it, its treerig.toml wouldn't load, or its Compose file
is too large or not a regular file. In a worktree that isn't
registered it prints `feature-x is not registered. Run 'treerig up' to create
its environment.` on stderr and exits 0.

As built (#203):

- **Rows.** The table lists the Compose services (sorted, as before), then the
  worktree's host routes, then its shared services. The shared services' detail
  lines (addresses, definition, who started it) are no longer in the text form:
  they are in `status --json` and `shared status`, and a consumer here that the
  shared container is not attached to reads `running (not connected)`. A
  shared service's URL follows the same rule as a service's, in the text form
  and in `status --json`, which has an entry type of its own for it
  (`shared status --json` keeps the routed address whether it runs or not).
- **JSON.** `services` holds the host routes after the services, with
  `"hostRoute": true`, a `state` of `listening` or `not_listening` and their
  `port`; each entry has `url` when it has one to show. `router` is `{"state":
  "running" | "stopped" | "unknown", "port"?, "detail"?}`, absent when `status`
  stopped before it read the services. `dockerError` is set only for Docker
  itself not answering (`Docker is not available: …`); a Compose failure is the
  `hint`.
- **The router.** `router.State` reads the container once (one `docker compose
  ps`, one `docker inspect`), asked while Compose is. It is `unknown` when
  Docker did not answer or the container could not be inspected (`Running`
  still calls such a container up, which is what `doctor` wants). A running
  router that another treerig root started, that has no ownership label, or
  that serves another port than this root's shows no URLs, and stderr says
  which: `The router is stopped, so no URL loads. Run 'treerig up' to start
  it.`, `The router runs on port N, not M. Run 'treerig router up'.`, `The
  router belongs to a different treerig root, so no URL is shown. Run 'treerig
  router down', then 'treerig up'.` or `The router's state couldn't be read, so
  no URL is shown. Run 'treerig doctor' to see why.` None is said when nothing
  is routed.
- **Host routes.** One TCP connect to `127.0.0.1:<port>` each, eight at a time,
  within one second together; a connect that has not finished by then is `not
  listening`. IPv6 is not tried: the router reaches a host process on IPv4.
  `listening` means a TCP listener is there, not that it is this worktree's
  process.
- **A named worktree.** `status` resolves it with `WithinDirectory`, so a path
  inside its directory names it, and reads the treerig.toml in the directory its
  index card recorded (`Resolved.Root`). The directory is judged by
  `worktreestate.Gatherer.RecordedDirectory`, the listing's evidence rule
  without the Git entry (Git is not asked about another repository): gone only
  when it is absent and its parent is a real, non-empty directory outside an
  automount; otherwise `unknown`, with the listing's hint. When Git can say which
  repository the directory is in and it is not the worktree's, the directory is
  not read (`unknown`). The label namespace is the registration's, then the
  card's, then that treerig.toml's. The treerig.toml is read only if it is a
  regular file of at most 1 MiB (checked on the open descriptor). The Compose
  file gets the same check before Compose is started, once, by path: it refuses
  what would hang or flood Compose, and is not a security boundary, since
  Compose reopens the file and also reads `include`, `extends`, `env_file` and
  override files that are not checked. Compose is asked for the
  services with `config --no-interpolate` (every `status`, not only a named
  worktree's), the one flag the minimum Compose (2.24.6) is certain to have;
  when Compose refuses that, it is asked once more without the flag. Without a name `status` needs a treerig.toml above
  the working directory, as before; with one it needs none. Every case that
  stops before the services (a worktree with no recorded directory, a missing
  or undetermined directory, one that is now another repository's) prints the
  header and a line on stderr that ends with `Directory: <path>` where there is
  one, and exits 0, since `status` reports states. A directory that is there
  with no loadable treerig.toml, or a Compose file that is too large or not a
  regular file, is an error, exit 1, as it is for the current worktree.
- **Not registered.** The slug in the sentence is the one `up` would give: from
  the branch when Git has an identity for the directory, else from the directory's
  name.
- **The stub.** `urls` prints `'treerig urls' is now 'treerig status'.` as an
  error (`[treerig] ERROR:` prefix, exit 1), with flag parsing off; `help urls`
  says the same.

### `list`

```
$ treerig list
   WORKTREE   STATE             URL                                  DIRECTORY
*  main       running           http://main.myapp.localhost          /home/sam/src/myapp
   feature-x  stopped           -                                    /home/sam/src/myapp.feature-x
   old-spike  directory missing  -                                    /home/sam/src/myapp.old-spike
```

On stderr, only when stderr is a terminal:

```
1 directory is gone: 'treerig remove --gone' lists what it would remove and asks.
Every repository: 'treerig list --all', or http://treerig.localhost
```

- The URL column shows the first routed service, with `+2 more` when there are
  others, and `-` while the worktree or the router is stopped; `list --json`
  carries all of them.
- Paths are absolute. The footer's first line reads `2 directories are gone` for
  more than one.
- Outside a repository, or with `--all`, a REPOSITORY column comes first and
  every registered worktree on the machine is listed. "Outside a repository"
  means outside every Git work tree. Neither needs a `treerig.toml`: they use
  `ContextWithoutConfig`, which still loads settings for the router's port and
  sets a `treerig.toml` that does not parse aside with a warning. Inside a Git
  repository, with a usable `treerig.toml`, a broken one or none, `list` shows
  that repository's worktrees; when treerig knows none, it says so and the
  stderr hint names `list --all`.
- The cost is one `docker ps -a` per label namespace and one `git worktree
  list` per repository, each with a timeout; a repository that doesn't answer
  shows `unknown`.
- The index address in the footer is the real one (with the router's port when
  it isn't 80), and the line is left out when the router isn't running.
- `list` takes no router lock and writes nothing, except `--refresh`, which
  rebuilds the index page under the router lock.
- `list` exits 0, and 1 when Docker didn't answer (the table is still printed,
  with `unknown` rows), as `status` does.

As built (#204):

- **Columns.** A marker column holds `*` for the worktree the command ran in
  (none outside a repository). REPOSITORY is the project name the last `up`
  recorded, and the domain when nothing was; WORKTREE is the slug. Rows are in
  the overview's order (domain, project, then branch or slug, with the
  worktrees whose directory is gone last). DIRECTORY is the live path where Git
  was asked, else the one the last `up` recorded, and `-` for none. Every cell
  goes through `text.Printable`.
- **URL.** The first routed service that runs (a container of it is running and
  healthy), in the order `treerig.toml` declares them, from the services the
  card holds under the worktree's own host and the router's port. `+N more`
  counts the other running ones. Host routes are left out: telling whether
  their process listens takes a connect each, which a listing does not make.
  The router is read once, started at the same time as Docker and within the
  same five seconds; with nothing to list the read is cancelled and its answer
  dropped, so a machine without Docker still lists nothing and exits 0. The notices of `status`
  about the router (stopped, another port, another root's, unreadable) are said
  once on stderr when a service runs whose URL they hide.
- **Git.** One `git worktree list` per repository that has a worktree, eight at
  a time, the whole phase within one five-second deadline (`worktreestate`'s
  `AskRepositories`; the repository the command runs in is asked at the same
  time, under the same bound, and Docker's inventory too). The repository the
  command runs in is asked through the working directory, any other through the
  first recorded directory (an absolute path to a directory) whose listing has
  an entry of that repository's identity; a directory that now belongs to
  another repository is passed over. A repository none of whose recorded
  directories exists is judged by those directories alone; one no card has a
  directory for is not asked about (its rows have no directory evidence, as
  before). Each repository's work runs in a goroutine the caller abandons at the
  deadline, so a hung mount cannot hold the command: it makes that repository's
  rows `unknown`, with `treerig couldn't check it: Git did not answer within
  5s.` (or Git's own words, or `The directories it was last seen in now belong
  to another repository`). `list` says so once as a warning; the refresh after
  `up`, `down`, `remove` and `rename`, which builds the page the same way and
  now also asks about other repositories, does not, so a repository that stays
  offline is not reported after every command.
- **Git's own run.** Every identity read, and `init`'s, runs `git -c core.fsmonitor=false -c
  core.hooksPath=/dev/null -c safe.bareRepository=explicit` with an environment
  of `PATH`, `HOME`, `TMPDIR`, `LANG` and `LC_*` from the entry point's, and
  the variables that say where the user's own Git configuration is
  (`XDG_CONFIG_HOME`, `GIT_CONFIG_GLOBAL`, `GIT_CONFIG_SYSTEM`,
  `GIT_CONFIG_NOSYSTEM`; it holds their `safe.directory` entries) and their
  limits on how far up Git looks (`GIT_CEILING_DIRECTORIES`,
  `GIT_DISCOVERY_ACROSS_FILESYSTEM`, which can make it find no repository,
  never another), then `LC_ALL=C` and `GIT_OPTIONAL_LOCKS=0`. No other `GIT_*` variable is inherited
  (`GIT_DIR`, `GIT_WORK_TREE`, `GIT_CONFIG_COUNT` and its `KEY_n`/`VALUE_n`,
  `GIT_CONFIG_PARAMETERS`, `GIT_EXEC_PATH`), and the `-c` settings win over the
  user's configuration. Each run has a 30-second timeout and a 4 MiB output
  cap. Only the entry point reads the process environment; a caller that
  passes none gives Git an empty one (`LC_ALL=C` and `GIT_OPTIONAL_LOCKS=0`),
  never an inherited one, so none can skip the allow-list by forgetting. `safe.bareRepository=explicit` refuses to find a
  bare repository by discovery, but a linked worktree's `.git` file names its
  repository, so `-C <worktree>` still answers for the `.bare` and gitfile
  layout; a test pins it.
- **The router's lock.** The snapshot is read before the lock is taken, which
  is held only to write the page, so a hung Git or Docker cannot hold `up`
  behind it. Under the lock a refresh reads the existing page's generation time
  (one bounded read of its head) and does not write when the page there is
  newer than its snapshot. A snapshot is dated when its read began, so a
  refresh whose read began earlier and finished later, however slow, cannot
  replace a newer page. A page dated after the current time was written
  before the clock was set back, and is replaced, so one bad date cannot stop
  every later refresh from writing. A lifecycle refresh gives Docker
  and Git the same five seconds, and `up` announces its URLs before it
  refreshes.
- **Nothing registered.** `list` asks Docker nothing and exits 0 on a machine,
  or in a repository, with no worktree to list, so it works where Docker is
  not installed. Git is still asked which repository the command runs in,
  since that decides what there is to list.
- **Stderr.** The footers are printed only when stderr is a terminal and the
  output is not `--json`. Until `remove --gone` lands (#211) the first reads `1
  directory is gone: 'treerig remove old-spike' removes its worktree.`
  or `2 directories are gone: 'treerig remove <slug>' removes one
  worktree.`; the second is `Every repository: 'treerig list --all', or
  http://treerig.localhost[:port]`, left out when the listing is already every
  repository and when the router does not serve this root's URLs. `--refresh`
  without `--all` inside a repository is an error: `--refresh rebuilds the
  overview, which lists every repository: add --all.` Outside a repository
  `--refresh` alone is enough.
- **JSON.** One object, `index --json`'s document with `entries[].status` named
  `state` as in every other command, and with `router`, `entries[].current` and
  `entries[].urls` added; `worktree list --json`'s array and its
  `labelNamespace` are gone. See [json-output.md](../json-output.md).
- **The stubs.** `index` prints `'treerig index' is now 'treerig list --all'.`
  and `worktree list` prints `'treerig worktree list' is now 'treerig list'.`,
  both as errors, with flag parsing off, exit 1.

### `doctor`

Healthy, by default, on stdout:

```
$ treerig doctor
Everything works.
  Docker 29.7, Compose 5.5, router running on 127.0.0.1:80
  feature-x.myapp.localhost: 3 of 3 services running, verify hook passed
```

With problems:

```
$ treerig doctor
2 problems.

  worker is not running: it exited with code 3.
    See why: 'treerig logs worker'

  The router is not running, so no worktree URL loads.
    Port 80 on 127.0.0.1 is not available.
    Free it, or set [router] port in /home/sam/.treerig/settings.toml.

Everything else works. Every check: 'treerig doctor -v'
```

With Docker down:

```
$ treerig doctor
1 problem.

  Docker isn't answering, so nothing that needs it was checked.
    Start Docker, then run 'treerig doctor' again.
```

- **New runtime checks**, for this worktree and the shared services it uses:
  each service is running and healthy, or has exited cleanly (code 0), which
  is a one-shot service such as `migrate` that has done its job and passes, as
  in `Classify`; each routed URL of a running service answers through the
  router; the router runs when any worktree on the machine runs. Machine-wide
  checks stay cheap; runtime checks don't reach other worktrees.
- **What fails.** A service that exited with a non-zero code, is unhealthy or
  keeps restarting; a worktree that is `partly running` or `failed`; the
  router stopped while a worktree runs; a URL of a running service that doesn't
  answer. A
  worktree stopped with `down` is fine, and so is a stopped router when no
  worktree runs.
- **Warnings** don't fail: a run with only warnings prints `Everything works,
  with 1 warning.` and lists it.
- **Causes before symptoms.** Checks declare what they depend on. When Docker
  doesn't answer, every check that needs it is `skip` ("not checked: Docker
  isn't answering"), and the first Docker timeout short-circuits the rest. In
  text, a symptom is listed under its cause; in `--json` every check stays,
  with new `causedBy` and `fix` fields. Check IDs don't change, except that
  `checkout.*` become `worktree.*` (see [Words](#words)).
- **Locks.** A runtime check on a worktree whose operation lock is held (an
  `up` in progress) is `skip`.
- **Pin.** A pin that fails or warns (`registry.teardown-pin`) is a problem in
  the default output; a development build with no pin is a warning naming
  `treerig teardown pin --latest`.
- **Time.** The runtime section has one deadline and runs its probes
  concurrently; a slow Docker is a warning, not a hang.
- **Exit.** 0 with no problem. When the `verify` hook failed and is the only
  problem, its own code (124 on timeout); otherwise 1. The hook's output stays
  on stderr. OS-specific hints (`ss`, `lsof`) appear with `-v` only.
- **The index page** is reported stale when it is older than the registry.
- **Backups** under the treerig root are listed with their size by `doctor -v`.

[doctor.md](../doctor.md) is rewritten around this.

### `remove`

```
$ treerig remove feature-x
Removing feature-x (feature-x.myapp.localhost) in myapp
  deletes 2 containers, 1 network, 2 volumes and its data,
  and its directory at /home/sam/src/myapp.feature-x, including 214 ignored
  files (.env, node_modules/, db.sqlite3, ...). The branch feature-x is kept.
  1 backup is kept, under /home/sam/.treerig/backups.
Remove feature-x.myapp.localhost? [y/N] y
Removed feature-x (feature-x.myapp.localhost): 2 containers, 1 network, 2 volumes, data, directory.
```

When the directory is kept:

```
$ treerig remove feature-x
Removing feature-x (feature-x.myapp.localhost) in myapp
  deletes 2 containers, 1 network, 2 volumes and its data.
  Its directory at /home/sam/src/myapp.feature-x is kept: it has uncommitted changes.
  The branch feature-x is kept.
Remove feature-x.myapp.localhost? [y/N] y
Removed feature-x (feature-x.myapp.localhost): 2 containers, 1 network, 2 volumes, data.
Kept /home/sam/src/myapp.feature-x. When you are done with it: 'git worktree remove /home/sam/src/myapp.feature-x'
```

Every line is stderr; `remove` writes nothing to stdout. The reason a directory
is kept is one of:

| Case | Reason | Next step printed |
|---|---|---|
| Modified or untracked files | `it has uncommitted changes` | `git worktree remove <path>`, adding `--force` if the changes can go |
| Detached HEAD with commits no branch holds | `it is on a detached HEAD with commits no branch has` | `git branch <name>` in the directory, then `git worktree remove <path>` |
| Locked with `git worktree lock` | `Git has it locked` | `git worktree unlock <path>`, then `git worktree remove <path>` |
| Submodules | `it has submodules, which Git won't remove` | `git worktree remove --force <path>` once you've checked them |
| The repository's main worktree | `it is the repository's main worktree` | none: `The repository's main worktree is never removed.` |
| The preflight failed or timed out | `Git couldn't check it` | `git worktree remove <path>` |
| `--keep-directory` | `you asked to keep it` | none |

Paths with spaces are quoted in the printed commands.

**Who does what.** The gate stays as [teardown.md](teardown.md) describes it:
the first act of `remove`, before any lock, and it `exec`s, so nothing of the
invoked build runs after it. What changes is what the pinned binary is asked to
do. It receives a stable hidden form, `treerig teardown run [--yes]
[--keep-directory] [--gone [--all]] [-v] [--config <path>] -- [<worktree>]`, built from what the
user asked for ([teardown.md](teardown.md), "The `teardown run` contract"), and
it does all of the steps below: it resolves the worktree, checks the
directory, prompts, tears down, and removes the directory. So trusted code also
decides what the prompt says and removes the directory. `teardown run` is a
permanent contract, listed beside the pin's others in
[teardown.md](teardown.md). A release build with no pin runs the same code in
its own process, relocated through `bin/` as today (a copy of itself, so the
directory it removes cannot take the running program with it); a development
build with no pin refuses as today, and with `--dev-teardown` the invoked build does all of it, relocated (#7) and warning,
as today.

**`teardown run` is never a way around the gate.** Run directly, it enforces
the same gate as `remove` and proceeds only as the pinned binary, the relocated
`--dev-teardown` copy, or a release build with no pin; the same holds for
`--gone`. It applies `remove`'s rules to its own arguments too, so `teardown
run --gone --all` refuses `--yes` however it is invoked. Tests beside
`TestTeardownGate` cover both.

**Older pins.** Before the exec the gate asks the pinned binary which contract
it speaks: it runs the stored binary, through the same verified descriptor as
the exec, with `teardown run --contract`, a short timeout, an allow-listed
environment variables and capped output. Only exit 0 with stdout exactly
`treerig-teardown-run 1` means the stable form; the number versions the
contract. `--help` can't be the probe: cobra answers it before checking
arguments, so an old binary exits 0 for `teardown run --help`. A test with a
fake old pin whose `--help` exits 0 asserts the legacy path. A pin without the
stable form (0.1.x) gets `worktree remove <uuid>`, with `--yes` only if the
user passed it, so the old binary still prompts in its own code. The gate
resolves the UUID and the main worktree read-only to do this, with the same Git
options and allow-listed environment variables as the pinned steps, runs the
old binary
from the target's main worktree with `--config` set to its `treerig.toml`, and
first prints `This pin (0.1.0)
predates directory removal: the directory at /home/sam/src/myapp.feature-x is
kept. Pin a newer release to remove directories too: 'treerig teardown pin
--latest'`.
The gate changes to that directory before the exec, since `exec` keeps the
working directory. When that `treerig.toml` is missing, it refuses and gives
the pin command. `remove --gone` with an older pin refuses and gives the pin
command, since one exec can't loop over several worktrees.

**The steps, in the pinned binary:**

1. Resolve the worktree. With no lock held, inventory what will be deleted and
   check the directory with `git status --porcelain --ignored` and `git worktree
   list --porcelain`, with a timeout. A preflight that fails or times out keeps
   the directory. Ignored files don't keep it, but the prompt names them, since
   they are deleted with it.
2. Prompt, with no lock held, so the worktree isn't blocked while the user reads.
3. Take the operation and development locks, then inventory again and recheck
   the directory: its path, HEAD, status, and which worktree is the main one. If
   anything differs from what the prompt said, stop with nothing deleted, and
   say so.
4. Write the `removing` marker, then tear down containers, networks, volumes,
   data and registration, proven by ownership labels, as today.
5. Remove the directory, still under the locks: `git -C <main worktree> -c
   core.fsmonitor=false -c core.hooksPath=/dev/null worktree remove <directory>`,
   without `--force`. Git's environment variables come from an allow-list (`PATH`,
   `HOME`, `TMPDIR`, `LANG` and `LC_*`), so no inherited `GIT_*` variable can
   point it elsewhere; the preflight uses the same. The directory is identified
   by identity, not by path: the recorded root (registration or index card) is
   only where treerig starts asking Git, and the entry it removes is the one in
   Git's list whose identity marker carries the target's worktree UUID, as
   `worktree remove` matches today. No match means the directory is treated as
   missing and kept. The path passed to Git is the exact one the prompt showed
   and step 3 confirmed, and the command never runs from inside the directory.
   The pinned binary runs from the pin store, outside every worktree's
   directory.

- **Exit.** 0 when everything in the plan was done, including a directory the
  plan said it would keep. 1 when the teardown fails, when step 3 stops, or when
  Git refuses something the preflight didn't foresee; then `[treerig] ERROR:
  Removed feature-x, but Git kept its directory: <Git's reason>.` and the
  command to finish it.
- **A crash between steps 4 and 5** leaves a directory with no record; `git
  worktree remove` finishes it. The locks are released through the same paths
  they were taken by, though the registration is gone, and `unlock` and
  `doctor` don't treat the leftover lock files as orphans; a test crashes
  between the two steps and checks both.
- **Without a terminal and without `--yes`**: `[treerig] ERROR: Cannot ask for
  confirmation without a terminal. Pass --yes to remove
  feature-x.myapp.localhost.` With `--yes`, the plan is still printed to stderr,
  as a record.
- **With a pin**, one line says so: `Removing with the pinned treerig 0.1.0.`
  The digest path and the second pinned-binary line go to `-v`.
- **The worktree you are in**: the last line is `You were in it. Run: cd
  /home/sam/src/myapp`.
- **One worktree per call.** `remove` takes one argument.
- **Keeping the worktree.** `down` stops the environment and keeps its data;
  `remove --keep-directory` deletes the environment, data included, and leaves
  a plain Git worktree, so the next `up` there starts afresh (a new
  registration and empty volumes). That is today's `worktree remove`.

### `remove --gone`

`remove --gone` removes every worktree of this repository whose state is
`directory missing`. It runs through the same gate as `remove` (`teardown run
--gone`), one worktree at a time, holding one worktree's locks at a time, and
replaces two of `remove`'s steps:

- **Instead of step 1's directory check**, which needs a directory to run `git
  status` in, its preflight is the `directory missing` evidence above,
  together with the registration's worktree UUID matching the identity Git
  recorded for that entry. Without both, the worktree is skipped.
- **Step 3** rechecks that evidence under the locks, and step 4 tears down the
  environment as `remove` does.
- **Step 5 doesn't run.** There is no directory left to remove, and `--gone`
  makes no Git change. It lists them with their path,
volumes and data size, then any warnings (a skipped repository, a path that
may have moved), so they sit right above the question, and asks once with the
count and the total data in the question itself (`Remove 3 worktrees and 4.2
GB of data? [y/N]`). It continues past a failure,
and exits 1 if any failed. `--all` does the same for every repository on the
machine and never accepts `--yes`. A repository Git couldn't read, and a
worktree whose state is `unknown`, are listed as skipped.

`remove` on a single worktree, running `git worktree remove`, is the only Git
write in the CLI. Git keeps listing the gone entries as prunable, so
`--gone` ends with the next step: `Git still lists them: run 'git worktree
prune' in /home/sam/src/myapp to clear them.`

### Confirmations

Five commands ask before they act, all the same way: they print the plan, then
a yes-or-no question whose default is No.

| Command | When it asks | Question |
|---|---|---|
| `remove` | always | `Remove feature-x.myapp.localhost? [y/N]` |
| `remove --gone` | always | `Remove 3 worktrees and 4.2 GB of data? [y/N]` |
| `shared down --volumes` | with `--volumes`, which deletes the shared services' data | `Delete the data of myapp's shared services? [y/N]` |
| `teardown pin` | always | `Pin this build for worktree removal? [y/N]` |
| `restore` | always | `Replace feature-x's data with this backup? [y/N]` |

- Only `y` or `yes`, in any case, followed by Enter, goes ahead. Anything
  else, including an empty answer or end of input without a newline, prints
  `Cancelled; nothing changed.` and exits 1.
- Input typed or pasted before the question appears never answers it: unread
  terminal input is discarded (`tcflush`, through the existing TTY code)
  immediately before the question is written. A pty test queues `y` before the
  prompt and expects the command to cancel.
- `remove`'s question names the host, so the last line before the answer
  carries the unambiguous name.
- `--yes` skips the question, and the plan is still printed to stderr as a
  record. `remove --gone --all` never accepts `--yes`.
- Prompts need stdin and stderr to be terminals and `CI` to be unset (see
  [Rendering](#rendering)).
- Nothing asks you to type a name or phrase. The plan is what makes the answer
  informed, so each plan names its target in full: the worktree's slug, host,
  repository and directory for `remove`; every worktree, its path and data size
  for `--gone`; the project and its volumes for `shared down --volumes`; the
  release, source, signer and digest for `teardown pin`, which keeps today's
  `no signature was checked` line for `--file` and its comparison with the pin
  it replaces.
- **`restore`** now asks, because it replaces a worktree's data. Its plan says
  what the backup is and what it replaces:

  ```
  Restoring feature-x (feature-x.myapp.localhost) from
  /home/sam/.treerig/backups/1b0c.../20261021T140312Z
    a backup of feature-x, taken 2026-10-21 14:03
    runs the restore hook (./scripts/restore.sh), which replaces feature-x's
    current data.
  Replace feature-x's data with this backup? [y/N]
  ```

  The backup's origin comes from the manifest `backup` writes beside a default
  bundle; a directory without one says `a backup treerig has no record of`, and
  a backup of another worktree says so (`a backup of login, taken ...`). The
  manifest's text goes through `text.Printable`.

### Everything else

- **`down [worktree]`** with nothing to stop: `feature-x.myapp.localhost is
  not running. Nothing to stop.` (or `is not registered`), exit 0. It still runs
  `compose down` while any container or network remains, and drops only
  Compose's `No resource found to remove` warning, matched exactly.
- **`rename <new-slug>`** renames under the operation and development locks as
  today. If the services run, it then starts them through an `up` that runs
  under the locks it already holds (an `upLocked` that `up` also uses), so
  Compose recreates the containers whose environment variables changed and no
  other
  command can slip in between. The lock is then held as long as `up --build`
  takes. The Compose project name and volumes don't change. It prints the plan
  first, refuses during an `up -f` session, and `--no-restart` leaves the
  services stopped. If the `up` fails, the rename stands and the message says to
  run `treerig up`. The lock design is in
  [locks.md](locks.md#renaming-and-restarting-under-one-hold-212). It prints
  the new URL only when the worktree runs
  and the router does: `feature-x is now login: http://login.myapp.localhost`.
- **`route add`** waits for the route as `up` does. On timeout it keeps the
  route, warns, and exits 0.
- **`open [service]`** opens the first routed service, or the named one, but
  only a URL treerig built for a route the router serves, with scheme `http`, a
  host ending in `.localhost` or a loopback address, and the router's port. The
  opener (`BROWSER`, `xdg-open` or `open`) gets the URL as an argument, never
  through a shell. With no opener (SSH, CI, an agent) it prints the URL on
  stdout and exits 0. It exits 1 when the service isn't running: `web is not
  running. Run 'treerig up'.` `open` reads `BROWSER` and `DISPLAY` only through
  the entry point.
- **`backup [dir]`** with no directory writes `<treerig root>/backups/<worktree
  UUID>/<timestamp>/`, with the repository and slug in a manifest beside the
  bundle, so a rename keeps the history. It is created with mode 0700, refuses
  an existing path, lives outside every directory, and is kept by `remove`. The
  path is a new storage location, added to `internal/layout` and
  [state.md](state.md). `backup` prints the path on stdout. An explicit
  directory inside the worktree's home still warns that `remove` deletes it.
- **`unlock`** with no argument clears this worktree's lock as `worktree unlock`
  does; `--router`, `--registry` and `--shared` name the machine's locks, and
  `--list` lists the held ones. The checks before clearing are unchanged
  ([lock-recovery.md](../lock-recovery.md)).
- **`router down`**: `Router stopped. 2 worktrees were routed through it; their
  URLs don't load until you run 'treerig up' in each.` No Compose lines.
- **`config validate`** stays, for CI and pre-commit hooks: it needs no Docker.
  It stops printing the control home. It and `doctor` warn about a
  `[commands]` entry with `$` followed by a name or `{`: `commands.<name>: runs
  without a shell, so $VAR is passed as written; put it in a script.`
- **`init`** validates what it wrote and says what to do next.
- **`shared`** messages name services (`mail`), never containers.
- **The missing-config error** is one sentence: `No treerig.toml in this
  repository. Run 'treerig init' at its root, or pass --config <path>.`
  Outside a repository the sentence says so instead. Discovery walks up from
  the working directory and stops at the nearest directory with a `.git` entry
  (a directory or a file), checking each directory first; it reads the file
  system, not Git, and outside a repository `--config` is the only way.
- **`--dev-teardown`** stays a flag on `remove`, hidden from help. It is never
  a setting or an environment variable (`internal/style` checks), and the
  refusal on a development build names it.
- **`teardown`** is listed by `help --all` on every build.
- **Help** gets examples for `route add`, `remove`, `run`, `backup`, `restore`,
  `list`, `down` and `shared up`. Long help shrinks to a paragraph and a link.

## Exit codes

| Command | 0 | 1 | Other |
|---|---|---|---|
| `up` | running | did not start | a hook's own code; 130, 143 or 129 ending `up -f` |
| `status` | any state | it couldn't read the worktree: Docker didn't answer, Compose couldn't read it, its treerig.toml wouldn't load, or its Compose file is too large or not a regular file (output printed where there is any) | |
| `list` | any state | Docker didn't answer (output still printed) | |
| `logs` | logs shown | the worktree isn't registered | 130 ending `-f` |
| `open` | opened, or URL printed | service not running | |
| `down` | stopped, or nothing to stop | failed | |
| `remove` | the plan was done | declined, teardown failed, the recheck stopped it, or Git refused unexpectedly | |
| `remove --gone` | every one removed | declined, or any failed | |
| `rename` | renamed (and restarted) | not renamed, or renamed but `up` failed | |
| `unlock` | cleared, or listed | refused by the checks | |
| `doctor` | no problem | a problem | the `verify` hook's code when it is the only problem |
| `config validate` | valid | invalid | |
| `restore` | restored | declined, or the restore hook failed | the hook's own code |
| `route add` | routed, even if not answering yet | not routed | |
| removed command stubs | | always | |

[output-and-exit-codes.md](../output-and-exit-codes.md) gains this table.

## What this design does not change

`treerig.toml` keys, the hook protocol, `run`'s exit codes, the meaning of
`--config`, storage names other than the new backups directory, the ownership
rule, the lock ordering, and `--json` key names except the state values,
the added fields and the renamed `doctor` check IDs. Lock holding changes only
where this note says so: `remove`
(prompt before the locks, recheck after) and `rename` (locks held across the
restart). `doctor` keeps the `verify` hook's exit code only when the hook is the
sole problem. `teardown run` is a new permanent contract. Restarting one
service and shells in containers
stay with Docker Compose.

## What changes for existing users

For the release notes. Before 1.0 nothing is frozen, so these are breaking
changes without a deprecation period beyond the one-release stubs.

- Removed: `dev` (`up -f`), `urls` (`status`), `index` (`list --all`),
  `worktree list|remove|rename|unlock` (`list`, `remove`, `rename`, `unlock`),
  `router up`, `router status`. Each stays for one release as a stub that names
  its replacement and exits 1.
- Renamed: `route ls|rm` to `route list|remove`, with `ls` and `rm` as short
  forms.
- Removed flags: `--domain`, and `--label-namespace` on `remove`.
- New: `-v`, `--progress`, `up -f`, `logs`, `open`, `list --all`, `list
  --refresh`, `remove --gone`, `--keep-directory`, `rename --no-restart`,
  `unlock --list`.
- `remove` also removes the directory, as the plan in its prompt says. A 0.1.x
  pin keeps it, and says so.
- `backup` without a directory writes under the treerig root.
- Confirmations are `[y/N]` questions instead of a typed name or phrase, and
  `restore` now asks, so a script that runs `restore` passes `--yes`.
- Hook output moves from stdout to stderr: a script that read a hook's output
  from stdout adds `2>&1`. `backup` prints the path it wrote on stdout.
- State words change in text and in JSON, with these breaking changes for
  scripts: `worktree list` `state` was `ready`, `pending` or `missing` and is
  now one of the nine; `status` and `shared status` service `state` `absent` is
  `not_created`, a `running` service with `detail` `unhealthy` is `unhealthy`,
  a restarting one is `restarting` (it was `starting`), and `exited` carries
  `exitCode`; `index` `entries[].status` `partial` is `partly_running` and
  `missing` is `directory_missing`; `status --json` and `list --json` gain
  `state`, `hint` and `exitCode` keys; `status --json` is printed with exit 1
  when Docker does not answer instead of nothing, and `list`, which replaces
  `worktree list` and `index`, exits 1 then too.
- `worktree list --json` and `index --json` become one document, `list
  --json`: an object where `worktree list` printed an array, `entries[].status`
  renamed `entries[].state`, `entries[].current`, `entries[].urls` and `router`
  added (absent when there is nothing to list), `labelNamespace` gone,
  entries in the overview's order (domain, project, branch or slug, directories
  that are gone last) and not domain then slug, and no rebuild of the page
  unless `--refresh` says so.
- The default text of `up`, `status`, `list`, `doctor`, `remove`, `down`,
  `router down` and the errors changes; plain notices lose `[treerig]`.
- Docker Compose's own progress is no longer printed by `up`, `down`, `router
  down`, `shared up`, `worktree remove` or `rename`; `-v` shows it. Failures
  still quote the last 50 lines of it.
- Exit codes: `down` with nothing to stop exits 0; `doctor` fails on a crashed
  service, a stopped router with worktrees running, and a URL that doesn't
  answer; `status` and `list` exit 1 when Docker doesn't answer.

## Owner decisions

Decided by the owner on 2026-10-23, as recommended.

1. **`remove` removes the directory**, after a preflight shown in the prompt,
   keeping dirty, detached, locked, submodule and main directories and the branch,
   all inside the pinned binary. This widens what the pin is trusted to do: it
   decides the prompt and deletes the directory, not only treerig's own
   resources, and [teardown.md](teardown.md) says so (#210). The alternative
   is a Git step in the invoking build, which runs unpinned code on the user's
   files. Decided: yes.
2. **`[commands]` stay shell-free**, with a warning for `$VAR`, not an error.
   Decided: yes.
3. **`dev` becomes `up -f`.** Decided: yes.
4. **An in-repo renderer, not Bubble Tea**, for 1.0. Decided: yes.
5. **Plain notices lose the `[treerig]` prefix**; errors and warnings keep it.
   It touches nearly every output fixture, in one mechanical pull request.
   Decided: yes.
6. **`doctor` fails on runtime problems** (a crashed service, a stopped router
   while worktrees run, a dead URL), not on a deliberate `down`.
   Decided: yes.
7. **State values change in `--json`.** Decided: yes.
8. **`backup` defaults under the treerig root.** Decided: yes.
9. **Hook output moves to stderr.** Decided: yes.
10. **Confirmations are `[y/N]`**, default No, for `remove`, `remove --gone`,
    `shared down --volumes`, `teardown pin` and the newly prompting `restore`;
    nothing asks to type a name or phrase. Decided: yes.

## Order of work

One concern per pull request, and each under 1,500 changed lines and 100 files,
tests, golden files and docs included ([CONTRIBUTING.md](../../CONTRIBUTING.md),
"Pull request size"). An issue that will not fit in one lists its pull-request
steps; each is sized before it is written. Each pull request changes the docs,
goldens, integration tests, completion goldens and
`.github/scripts/release-smoke.sh` that its behaviour touches, adds its line to
the upgrade notes and the changelog when a user or a script sees the change,
and lists the deleted and rewritten fixtures in its description.
`release-smoke.sh` picks its expectations from the release under test, because
it runs from `main` against older tags.

**Built.**

1. This design, merged and decided (#197).
2. Plain notices lose `[treerig]` (#198, #221).
3. Grouped help, `help --all`, flags only where they apply (#199, #222).
4. Commands that don't need a `treerig.toml` (#200, #223).
5. Naming a worktree by UUID, host, path or slug (#201, #224).
6. One set of state words (#202, #225); its review's follow-ups are #253.
7. `status` with URLs and the router's state; `urls` a stub (#203, #226).
8. `list` at top level; `worktree list` and `index` stubs (#204, #228), after
   the overview rename `internal/checkoutindex` → `internal/overview` landed
   on its own (#254).
9. Quiet output and `-v`, hook output on stderr, the plain progress writer
   (#205, #229).

**What remains, in waves.** A wave starts once the one before it has merged,
except where an issue says otherwise. Within a wave the issues are
independent, unless a dependency is named.

- **Wave 0, small and independent:** #253 (step 6's follow-ups); #240
  (`treerig.toml` discovery stops at the repository, before #210, whose gate
  uses discovery); #259 (the minimum Git version); #189; #243 (the old-pin leg
  pins v0.1.0); #250 (`backup`'s default directory, a stored-state change that
  #211's plan and #214's `restore` read); #241 and #246 seeded with steps 2
  to 9; #247 (`route list|remove`); #248 (`init` validates); #249 (`open`);
  #258 (`status -v` names the Compose project); #251's `config validate` half.
- **Wave 1:** #214's first step (the `[y/N]` prompt and
  the prompts that exist, before #211 writes `remove`'s); #207's first step
  (`logs`); #209 (the route wait, which shares `doctor`'s route probe); #262
  (CI records Docker and Compose versions and covers Compose 2.24.6).
- **Wave 2:** #206 (the `up` failure summary, needing `logs`); #266 (`up
  -f`, with `dev` a stub and locks.md); #208 (live progress); #210's first three
  steps (teardown.md, `teardown run` and `--contract`, the 0.1.x fallback);
  #215's first step (`causedBy` and `fix`, after #253); #261 (the upgrade
  test).
- **Wave 3, one at a time,** since each moves a command, its completions and
  its goldens in `internal/cli`: #211 (`remove`, after #240, #250, #253,
  #259, #214's first step and #210's first three); #213 (`unlock`); #212
  (`rename`, after #266); #256 (`down [worktree]`); #214's
  `restore` step; #210's release-smoke legs with #243, and #260.
- **Wave 4:** #215's remaining steps (the runtime checks after #209, the
  `checkout.*` → `worktree.*` ID rename, the verdict-first output, the exit
  rule); #257 (`router up` and `router status` as stubs, after #215's checks);
  #251's `doctor` half.
- **Wave 5, finishing:** #217 (first-screen wording and one-line
  descriptions; the global flags' help text in a pull request of its own);
  #218 ("checkout" removed: the `internal/style` test with an allow-list
  first, then the areas, landed back to back, each shrinking the list); #241
  and #246 checked against [What changes for existing
  users](#what-changes-for-existing-users); #192 (the agent guide, after #207,
  #266 and #215); #264 (the real-machine checklist, on the release candidate);
  #242.

Then 1.0. A release later, #219 removes the stubs. After 1.0: #29, the
migration harness. The only stored format 1.0 changes is the index card, which
every `up` rewrites; a reader for the previous version covers it, so
the harness waits for a store that is read back as state.

Docs that quote changed commands or output change in the pull request that
changes them: the README; getting-started, commands, worktrees, doctor,
output-and-exit-codes, json-output, troubleshooting, host-routes, overview,
teardown-pin, concepts, glossary, install, hooks, routing, shared-services,
platforms, compose, settings, lock-recovery, trust-model, configuration,
upgrading-from-a-pre-rename-build under `docs/`; `treerig.example.toml`,
CONTRIBUTING.md and AGENTS.md; and `docs/upgrading-to-1.0.md` and
CHANGELOG.md. Design notes change where this
design changes what they decide (locks, teardown, state), and each note that
uses a replaced command name gets a one-line note that the names were replaced
in 1.0. On every pull request, `TestRemovedNames` in `internal/style` keeps
every removed command out of everything but the places CONTRIBUTING.md,
"User-visible changes", lists. Each pull request that removes a command adds it to
`removedNames`, and #219, which removes the stubs a release later, deletes their
entries from `removedNameAllowed`.
