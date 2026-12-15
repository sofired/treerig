# Command reference

Every command `treerig help --all` lists, in that order: its synopsis, flags, what it writes to stdout and to stderr, how it exits, and one example. Each section links the page that holds the detail. `treerig <command> --help` prints the same flags.

## Conventions

- **Flags on every command:** `-h`, `--help`; `-v`, `--verbose` (shows what treerig runs, on stderr); `--progress auto|plain` (`plain` prints one line per change and never redraws; `auto`, the default, prints the same lines today). `-V`, `--version` prints the version and is accepted only on its own: `treerig -V`.
- **`--config <path>`** names the `treerig.toml` to read; without it treerig uses the nearest one in the repository. A command that reads no `treerig.toml` (`init`, `router`, `teardown`, `config schema`, `completion`, `help`) refuses it.
- **`--json`** prints one machine-readable document on stdout; see [Machine-readable output](json-output.md).
- **Streams:** results go to stdout. Notices, progress, prompts, warnings and errors go to stderr, and so does the output of every hook. Errors and warnings start with `[treerig] ERROR:` or `[treerig] WARNING:`.
- **Exit codes:** 0 is success. A refusal or failure treerig reports is 1, with the reason on stderr. A hook's or a `run` command's own exit code becomes treerig's. 124 means something did not answer in time: a hook past its `[hooks.timeout]` limit, or Docker for `down`. `dev` ends with the status of the signal that ended it: 130, 143 or 129. See [Output and exit codes](output-and-exit-codes.md).
- **Groups:** a command that only groups subcommands (`worktree`, `config`, `route`, `router`, `shared`, `teardown`, `completion`), run with no subcommand, prints its help on stderr and exits 1.
- **Naming a worktree:** `status`, `remove`, `worktree remove` and `worktree unlock` take its UUID, its host, the path to its directory (starting `./`, `../`, `/` or `~`) or its slug. With no name, they act on the worktree you are in. See [Naming a worktree](worktrees.md#naming-a-worktree).

## `init`

```text
treerig init
```

Writes a starter `treerig.toml` at the root of the Git repository you run it in, naming the Compose file found there (`compose.yaml` if none), with a commented-out service and hooks to fill in. It refuses to replace an existing `treerig.toml`.

- **Flags:** none.
- **Stdout:** nothing.
- **Stderr:** that it wrote the file, a warning when no Compose file was found, and the next step.
- **Exit:** 0; 1, writing nothing, outside a Git repository or when `treerig.toml` is already at the root; 127 when Git is not on `PATH`.
- **Example:** `treerig init`
- **Detail:** [Getting started](getting-started.md), [Configuration](configuration.md).

## `up`

```text
treerig up [services...] [--config <path>] [--reallocate-port <service>]...
```

Registers this worktree, starts the shared router and its services, and runs its hooks. Name services to start only those; with none, it starts every service.

- **Flags:** `--reallocate-port <service>` moves a routed service to a new loopback port (repeatable).
- **Stdout:** the URL table.
- **Stderr:** what happened, in treerig's own words; every hook's output. `-v` adds Docker Compose's own progress.
- **Exit:** 0; 1 on a refusal or failure; the failing hook's own code, or 124 when a hook timed out.
- **Example:** `treerig up`
- **Detail:** [Getting started](getting-started.md), [Hooks](hooks.md), [Routing](routing.md#ports).

## `dev`

```text
treerig dev [--config <path>]
```

Does everything `up` does, then follows the logs of the worktree's services until you press Ctrl-C. The services keep running afterwards. While the session is attached, `worktree remove` and a second `dev` refuse.

- **Flags:** `--config` only.
- **Stdout:** `up`'s URL table, then each container's stdout.
- **Stderr:** `up`'s notices, each container's stderr, and one notice when following starts and one when the session ends, including `The development session of <host> ended (its output closed).` when stdout or stderr closes.
- **Exit:** `up`'s when `up` fails; 130 for Ctrl-C, 143 for SIGTERM, 129 for SIGHUP; 0 when stdout or stderr closes; non-zero when the log follower ends on its own.
- **Example:** `treerig dev`
- **Detail:** [Development sessions](worktrees.md#development-sessions).

## `down`

```text
treerig down [--config <path>]
```

Stops this worktree's services and keeps its data. With nothing running, it says so and exits 0.

- **Flags:** `--config` only.
- **Stdout:** nothing.
- **Stderr:** what it stopped, or that nothing was running or registered, ending `Nothing to stop.`
- **Exit:** 0; 1 on a failure; 124 when Docker does not answer within 30 seconds while it checks what is left, before it changes anything.
- **Example:** `treerig down`
- **Detail:** [Output and exit codes](output-and-exit-codes.md), [Worktrees](worktrees.md).

## `status`

```text
treerig status [worktree] [--config <path>] [--json]
```

Shows a worktree's services, their state and their URLs. A URL appears only while its service runs and the router's container is up; nothing is fetched over HTTP.

- **Flags:** `--json`.
- **Stdout:** the table, or with `--json` the document. A worktree that is not registered prints nothing, or with `--json` a report with no services.
- **Stderr:** a notice when the worktree is not registered, and why no URL loads when the router is the reason.
- **Exit:** 0 whatever the state; 1 when it could not read the worktree (Docker did not answer, Compose could not read it, its `treerig.toml` would not load, or its Compose file is too large or not a regular file).
- **Example:** `treerig status feature-x`
- **Detail:** [State words](state-words.md), [Machine-readable output](json-output.md).

## `list`

```text
treerig list [--all] [--refresh] [--config <path>] [--json]
```

Alias: `ls`. Lists this repository's worktrees with their state, the URL of the first service that loads and their directory. Outside a repository, or with `--all`, it lists every registered worktree on the machine.

- **Flags:** `--all` (every repository); `--refresh` (rebuilds the overview page under the router's lock; needs `--all` inside a repository); `--json`.
- **Stdout:** the table, or with `--json` the document.
- **Stderr:** notices. On a terminal, how many directories are gone and, inside a repository, where the overview page is.
- **Exit:** 0; 1 when Docker did not answer (the table is still printed, with `unknown` states).
- **Example:** `treerig list --all`
- **Detail:** [State words](state-words.md), [The overview](overview.md).

## `remove`

```text
treerig remove [worktree] [--config <path>] [--domain <domain>] [--label-namespace <namespace>] [--yes]
```

Alias: `rm`. Removes a worktree's environment: containers, volumes, networks, images, home and registration. It keeps the worktree's directory. It proves each resource belongs to the worktree before it removes it, and asks you to type the hostname unless you pass `--yes`. It is the same command as [`worktree remove`](#worktree-remove).

- **Flags:** `--domain` narrows a slug registered under more than one domain; `--label-namespace` supplies the Docker label namespace when nothing on disk records it; `--yes` skips the confirmation phrase. Every build also accepts `--dev-teardown`, which `--help` does not list: it removes with the invoked build instead of the pinned binary, and warns on every run (see [Teardown pin](teardown-pin.md)).
- **Stdout:** nothing.
- **Stderr:** the plan, the confirmation prompt, progress, and any refusal. When a pin is used, two lines naming the pinned binary.
- **Exit:** 0; 1 on a refusal or failure, including a development build with no pinned teardown binary; a signal after the removal started ends it with that signal and leaves the worktree reading `removing`.
- **Example:** `treerig remove feature-x --yes`
- **Detail:** [Removing a worktree](worktrees.md#removing-a-worktree), [Teardown pin](teardown-pin.md).

## `worktree`

```text
treerig worktree <remove|rename|unlock>
```

Groups the commands that manage registered worktrees. Each subcommand has its own section.

- **Detail:** [Worktrees](worktrees.md).

### `worktree remove`

```text
treerig worktree remove [worktree] [--config <path>] [--domain <domain>] [--label-namespace <namespace>] [--yes]
```

Removes a worktree's environment: containers, volumes, networks, images, home and registration. It proves each resource belongs to the worktree before it removes it, and asks you to type the hostname unless you pass `--yes`.

- **Flags:** `--domain` narrows a slug registered under more than one domain; `--label-namespace` supplies the Docker label namespace when nothing on disk records it; `--yes` skips the confirmation phrase. Every build also accepts `--dev-teardown`, which `--help` does not list: it removes with the invoked build instead of the pinned binary, and warns on every run (see [Teardown pin](teardown-pin.md)).
- **Stdout:** nothing.
- **Stderr:** the plan, the confirmation prompt, progress, and any refusal. When a pin is used, two lines naming the pinned binary.
- **Exit:** 0; 1 on a refusal or failure, including a development build with no pinned teardown binary; a signal after the removal started ends it with that signal and leaves the worktree reading `removing`.
- **Example:** `treerig worktree remove feature-x --yes`
- **Detail:** [Removing a worktree](worktrees.md#removing-a-worktree), [Teardown pin](teardown-pin.md).

### `worktree rename`

```text
treerig worktree rename <new-slug> [--config <path>]
```

Changes the slug the worktree you run it from is registered under, and with it its hostname. It refuses a slug another worktree holds in the same domain, the reserved slug `shared`, and a worktree that still has containers, running or stopped: run `treerig down` first.

- **Flags:** `--config` only.
- **Stdout:** nothing.
- **Stderr:** `Renamed <old host> to <new host>.` and the `up` to run next; or that it is already registered under that slug.
- **Exit:** 0; 1 on a refusal or failure.
- **Example:** `treerig worktree rename feature-y`
- **Detail:** [Renaming a worktree](worktrees.md#renaming-a-worktree).

### `worktree unlock`

```text
treerig worktree unlock [worktree] [--config <path>] [--domain <domain>] [--holder-unverifiable] [--registry | --router | --shared]
```

Clears a dead holder's lock on a worktree, its repository's shared services, the registry or the router, once the holder and anything it left running is checked gone.

- **Flags:** `--registry`, `--router` and `--shared` clear that lock instead of the worktree's; `--domain` narrows a slug registered under more than one domain; `--holder-unverifiable` accepts a holder this machine cannot check, once you have made sure it is gone.
- **Stdout:** nothing.
- **Stderr:** what it verified and what it cleared.
- **Exit:** 0; 1 and nothing cleared when the holder may be alive, it left a process running, or the lock changed while it looked.
- **Example:** `treerig worktree unlock feature-x`
- **Detail:** [Lock recovery](lock-recovery.md).

## `run`

```text
treerig run [name] [-- args...] [--config <path>]
```

Runs one of the commands `treerig.toml` declares under `[commands]`, in this registered worktree, with its `TREERIG_*` environment. Everything after `--` goes to the command. It runs on the terminal, so it can prompt and answer Ctrl-C itself. Unless the command sets `lock = false`, it holds the worktree's lock while it runs.

- **Flags:** `--config` only. Flags after the name are treerig's own; the command's go after `--`.
- **Stdout:** only what the command writes.
- **Stderr:** only what the command writes, and treerig's own errors.
- **Exit:** the command's exit code; 1 when the name is missing or unknown.
- **Example:** `treerig run apply -- -auto-approve`
- **Detail:** [Hooks](hooks.md#commands).

## `backup`

```text
treerig backup [dir] [--config <path>]
```

Runs the `backup` hook, in this registered worktree, which must have a running service, with the bundle directory as its first argument. The directory is created, or must be empty if it exists; without one the bundle goes to a timestamped directory under the worktree's home.

- **Flags:** `--config` only.
- **Stdout:** the path of the bundle it wrote.
- **Stderr:** the hook's output, the closing line and any warning.
- **Exit:** the hook's exit code; 1 when it refuses to run; 124 when the hook timed out.
- **Example:** `dir=$(treerig backup)`
- **Detail:** [Backup and restore](hooks.md#backup-and-restore).

## `restore`

```text
treerig restore <dir> [--config <path>]
```

Runs the `restore` hook on a bundle directory, in this registered worktree, which must have a running service. The directory must already exist; a bundle that a backup did not finish is refused.

- **Flags:** `--config` only.
- **Stdout:** nothing.
- **Stderr:** the hook's output and treerig's notices.
- **Exit:** the hook's exit code; 1 when it refuses to run; 124 when the hook timed out.
- **Example:** `treerig restore ./bundle`
- **Detail:** [Backup and restore](hooks.md#backup-and-restore).

## `route`

```text
treerig route <add|rm|ls>
```

Routes a hostname of this worktree to a process running on the host (a dev server, an API run from the IDE), through the same router as its services. The process must listen on `127.0.0.1`. The subcommands need a registered worktree: run `treerig up` first. `up` and `down` leave host routes alone; `worktree remove` removes them.

- **Detail:** [Host routes](host-routes.md).

### `route add`

```text
treerig route add <name> --port <port> [--subdomain <label>] [--path </prefix>] [--config <path>]
```

Routes the worktree's hostname, or a subdomain or path of it, to the process on `127.0.0.1:<port>`. The name must not be a service's or another host route's.

- **Flags:** `--port` (required); `--subdomain` routes `<subdomain>.<this worktree's host>`; `--path` routes only that URL path prefix, which must start with `/`.
- **Stdout:** nothing.
- **Stderr:** the route it added, and a note when nothing listens on the port yet.
- **Exit:** 0; 1 on a refusal or failure.
- **Example:** `treerig route add web --port 5173 --subdomain app`
- **Detail:** [Host routes](host-routes.md).

### `route rm`

```text
treerig route rm <name> [--config <path>]
```

Removes a host route: its route file, then its entry in the registration.

- **Flags:** `--config` only.
- **Stdout:** nothing.
- **Stderr:** the route it removed.
- **Exit:** 0; 1 on a refusal or failure.
- **Example:** `treerig route rm web`
- **Detail:** [Host routes](host-routes.md).

### `route ls`

```text
treerig route ls [--config <path>] [--json]
```

Lists this worktree's host routes, one per line: the name, the URL it answers on and the port it targets.

- **Flags:** `--json` prints an array of `{name, url, port}`, plus `subdomain` and `path` when the route has them.
- **Stdout:** the routes.
- **Stderr:** a notice when there are none.
- **Exit:** 0; 1 when the worktree is not registered.
- **Example:** `treerig route ls --json`
- **Detail:** [Host routes](host-routes.md).

## `doctor`

```text
treerig doctor [--config <path>] [--json]
```

Checks prerequisites, the registry, the router and this worktree, and runs its `verify` hook. It takes no lock, writes nothing and repairs nothing.

- **Flags:** `--json`.
- **Stdout:** the report, or with `--json` the document.
- **Stderr:** one line saying how it went, and the `verify` hook's output.
- **Exit:** 0 when no check failed (warnings and skips do not count); the `verify` hook's own code when it ran and failed; 124 when it timed out; 1 for any other failure.
- **Example:** `treerig doctor --json`
- **Detail:** [Doctor](doctor.md).

## `config`

```text
treerig config <validate|show|schema>
```

Inspects the project configuration.

- **Detail:** [Configuration](configuration.md).

### `config validate`

```text
treerig config validate [--config <path>]
```

Parses and validates `treerig.toml`.

- **Flags:** `--config` only.
- **Stdout:** that the file is valid, its project, domain and counts, and the control home.
- **Stderr:** the errors when it is not valid.
- **Exit:** 0 when valid; 1 otherwise, including when there is no `treerig.toml`.
- **Example:** `treerig config validate`
- **Detail:** [Configuration](configuration.md).

### `config show`

```text
treerig config show [--config <path>]
```

Prints the resolved configuration as JSON.

- **Flags:** `--config` only.
- **Stdout:** the JSON.
- **Stderr:** errors only.
- **Exit:** 0; 1 when the file cannot be read or is not valid.
- **Example:** `treerig config show | jq .project`
- **Detail:** [Configuration](configuration.md).

### `config schema`

```text
treerig config schema
```

Prints the JSON Schema (draft-07) of `treerig.toml`, for editors to complete and check it with. It needs no `treerig.toml`, and it cannot state every check: `config validate` makes the rest.

- **Flags:** none.
- **Stdout:** the schema.
- **Stderr:** errors only.
- **Exit:** 0.
- **Example:** `treerig config schema > treerig.schema.json`
- **Detail:** [Editor support](configuration.md#editor-support).

## `router`

```text
treerig router <up|status|down>
```

Manages the shared local router. There is one router container per Docker daemon.

- **Detail:** [Routing](routing.md).

### `router up`

```text
treerig router up
```

Starts the shared router and waits until it is healthy.

- **Flags:** none.
- **Stdout:** nothing.
- **Stderr:** where the router is up and where its index is.
- **Exit:** 0; 1 on a refusal or failure, including a router another treerig root started.
- **Example:** `treerig router up`
- **Detail:** [Routing](routing.md).

### `router status`

```text
treerig router status
```

Reports whether the shared router is running as expected.

- **Flags:** none.
- **Stdout:** the status line (`running on <address>, <mode> mode`, `not running (would use <address>)` or `degraded on <address>, <mode> mode`) and a line saying which port was resolved and from where.
- **Stderr:** each problem as a `Router problem:` line; `Router state unknown:` when Docker could not be asked.
- **Exit:** 0 for running and for not running; 1 for degraded or when Docker could not be asked.
- **Example:** `treerig router status`
- **Detail:** [Output and exit codes](output-and-exit-codes.md), [Routing](routing.md).

### `router down`

```text
treerig router down
```

Stops the shared router. Worktree services keep running but are no longer routed.

- **Flags:** none.
- **Stdout:** nothing.
- **Stderr:** that the router stopped and how many worktrees were routed through it, or that it was not running.
- **Exit:** 0; 1 on a failure.
- **Example:** `treerig router down`
- **Detail:** [Routing](routing.md).

## `shared`

```text
treerig shared <up|down|status>
```

Shared services run once per repository, in a Compose project of their own, and are connected to each worktree whose services use them. Declare them under `[shared]` in `treerig.toml`.

- **Detail:** [Shared services](shared-services.md).

### `shared up`

```text
treerig shared up [name...] [--config <path>] [--recreate] [--reallocate-port <name>:<container port>]...
```

Starts the named shared services, or all of them, and reconnects every worktree that uses them. A running service whose definition differs from this worktree's is refused unless you pass `--recreate` with its name (`--recreate` needs at least one name).

- **Flags:** `--recreate` replaces running services with this worktree's definition, keeping their data; `--reallocate-port` moves a container port to a new loopback port, refused while the service runs (repeatable).
- **Stdout:** nothing.
- **Stderr:** what happened, in treerig's own words.
- **Exit:** 0; 1 on a refusal or failure.
- **Example:** `treerig shared up mailpit`
- **Detail:** [Shared services](shared-services.md#commands).

### `shared down`

```text
treerig shared down [name...] [--config <path>] [--label-namespace <namespace>] [--volumes] [--yes]
```

Stops and removes the named shared services' containers, or all of them. Their data and pinned ports are kept unless you pass `--volumes`, which asks you to confirm.

- **Flags:** `--volumes` also deletes the data volumes and releases the pinned ports; `--yes` skips the confirmation phrase; `--label-namespace` supplies the Docker label namespace when there is no usable `treerig.toml`.
- **Stdout:** nothing.
- **Stderr:** progress, the `--volumes` prompt and any warning.
- **Exit:** 0, including when there is nothing to stop; 1 on a refusal or failure.
- **Example:** `treerig shared down --volumes mailpit`
- **Detail:** [Shared services](shared-services.md#commands).

### `shared status`

```text
treerig shared status [--config <path>] [--json]
```

Shows the shared services: state, addresses, definition and connection.

- **Flags:** `--json`.
- **Stdout:** the table, or with `--json` the document.
- **Stderr:** a notice when `treerig.toml` declares no shared services.
- **Exit:** 0; 1 when it could not read them.
- **Example:** `treerig shared status --json`
- **Detail:** [Shared services](shared-services.md).

## `teardown`

```text
treerig teardown <pin|status>
```

The pinned teardown binary is the build of treerig that `worktree remove` runs in place of whichever build you invoke, so that code from a branch does not run during a removal. These commands install the pin and check it.

- **Detail:** [Teardown pin](teardown-pin.md).

### `teardown pin`

```text
treerig teardown pin (--release <X.Y.Z> | --latest | --file <path> --sha256 <hex> --release <label>) [--yes]
```

Pins a treerig release, downloaded and verified with cosign, or a binary you have verified yourself, as the teardown binary. It shows the plan and asks you to type a phrase first.

- **Flags:** `--release` names the release to download (no leading `v`), or with `--file` a label for the pin; `--latest` takes the newest release that is not a pre-release; `--file` pins a local binary, and needs `--sha256` and `--release`; `--yes` skips the confirmation phrase.
- **Stdout:** nothing.
- **Stderr:** the plan it will pin, the confirmation prompt, and `Pinned the teardown binary: release <release> (<platform>), stored at <path>.`
- **Exit:** 0; 1 on a refusal or failure.
- **Example:** `treerig teardown pin --latest`
- **Detail:** [Teardown pin](teardown-pin.md#getting-a-pin).

### `teardown status`

```text
treerig teardown status [--json]
```

Checks the teardown pin on this machine: that it can be read, and that the stored binary for this platform exists and has the sha256 the pin records.

- **Flags:** `--json`.
- **Stdout:** the report, whose last line says what `worktree remove` would do, or with `--json` one document whose `"removal"` is `"pin"`, `"this-build"` or `"refuse"`.
- **Stderr:** the reason for any problem, and warnings about what would make removal refuse.
- **Exit:** 0 when removal would run; 1 for any other problem, including a development build with no pin.
- **Example:** `treerig teardown status --json`
- **Detail:** [Teardown pin](teardown-pin.md).

## `completion`

```text
treerig completion <bash|zsh|fish|powershell>
```

Prints a shell completion script. Each subcommand takes `--no-descriptions` to leave the descriptions out.

- **Detail:** [Shell completion](install.md#shell-completion).

### `completion bash`

```text
treerig completion bash [--no-descriptions]
```

Prints the completion script for bash, which needs the `bash-completion` package.

- **Flags:** `--no-descriptions`.
- **Stdout:** the script.
- **Stderr:** nothing.
- **Exit:** 0.
- **Example:** `source <(treerig completion bash)`
- **Detail:** [Shell completion](install.md#shell-completion).

### `completion zsh`

```text
treerig completion zsh [--no-descriptions]
```

Prints the completion script for zsh.

- **Flags:** `--no-descriptions`.
- **Stdout:** the script.
- **Stderr:** nothing.
- **Exit:** 0.
- **Example:** `treerig completion zsh > "${fpath[1]}/_treerig"`
- **Detail:** [Shell completion](install.md#shell-completion).

### `completion fish`

```text
treerig completion fish [--no-descriptions]
```

Prints the completion script for fish.

- **Flags:** `--no-descriptions`.
- **Stdout:** the script.
- **Stderr:** nothing.
- **Exit:** 0.
- **Example:** `treerig completion fish | source`
- **Detail:** [Shell completion](install.md#shell-completion).

### `completion powershell`

```text
treerig completion powershell [--no-descriptions]
```

Prints the completion script for PowerShell.

- **Flags:** `--no-descriptions`.
- **Stdout:** the script.
- **Stderr:** nothing.
- **Exit:** 0.
- **Example:** `treerig completion powershell | Out-String | Invoke-Expression`
- **Detail:** [Shell completion](install.md#shell-completion).

## `help`

```text
treerig help [command] [--all]
```

Prints help for a command. `treerig help --all` also lists the commands the default screen leaves out.

- **Flags:** `--all`.
- **Stdout:** the help.
- **Stderr:** nothing, or, when the command path names no command, the nearest help.
- **Exit:** 0; 1 when the command path names no command.
- **Example:** `treerig help --all`
- **Detail:** this page.
