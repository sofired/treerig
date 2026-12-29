# Troubleshooting

The failures people hit most: the message you see, how to fix it, and why it happens.

Start with `treerig doctor`: it checks prerequisites, the registry, locks, the router and this checkout, and it names what is wrong. The entries below quote what treerig prints; a name, path, port or number in a quote stands for your own. Run as `trig`, the `[treerig]` prefix on errors and warnings reads `[trig]`, and some hints still say `treerig`; either name works.

Jump to:

- [A hostname does not resolve](#a-hostname-does-not-resolve)
- [A dev server answers 403 or "Invalid Host header"](#a-dev-server-answers-403-or-invalid-host-header)
- [Port 80 is taken](#port-80-is-taken)
- [A service declares no port](#a-service-declares-no-port)
- [The hostname answers 502 Bad Gateway](#the-hostname-answers-502-bad-gateway)
- [A route is stale](#a-route-is-stale)
- [A lock is held](#a-lock-is-held)
- [Refusing to use state from a newer treerig](#refusing-to-use-state-from-a-newer-treerig)
- [A treerig root or `settings.toml` is not private to you](#a-treerig-root-or-settingstoml-is-not-private-to-you)
- [No treerig.toml in this repository](#no-treerigtoml-in-this-repository)
- [`remove` refuses to run](#remove-refuses-to-run)
- [`remove` cannot delete a directory](#remove-cannot-delete-a-directory)
- [`doctor` reports a failure](#doctor-reports-a-failure)
- [Rootless or remote Docker is refused](#rootless-or-remote-docker-is-refused)
- [Git is too old](#git-is-too-old)
- [Docker Compose is too old](#docker-compose-is-too-old)
- [A pinned port is held](#a-pinned-port-is-held)
- [`up` prints no Docker Compose output](#up-prints-no-docker-compose-output)

## A hostname does not resolve

Chrome opens the URL, but `curl`, Safari or a language HTTP library cannot find the host. `curl` says the following; that wording is `curl`'s, not treerig's.

```text
curl: (6) Could not resolve host: feature-login.acme.localhost
```

**Fix:** run `curl -sSI http://treerig.localhost` and read the answer. If the router is not on port 80, add its port, as in `curl -sSI http://treerig.localhost:8080`. `treerig router status` prints the port and says whether `TREERIG_ROUTER_PORT`, `[router] port` in `settings.toml` or the default of 80 chose it; `treerig doctor` says the same.

- An `HTTP/1.1` status line: resolution works, and the router answered.
- `Could not resolve host`: add the hostname of every service `treerig status` lists (`<slug>.<domain>` and any `<subdomain>.<slug>.<domain>`; start the worktree first, as `status` shows a URL only for a running service), plus `treerig.localhost`, to `/etc/hosts` (it has no wildcards), or use `curl --resolve`.
- A connection error: resolution works and the router is not running. Run `treerig router up`.

**Why:** Chrome and Firefox map `*.localhost` to your own machine themselves. Other clients use the system resolver, and on plain glibc or musl systems (Debian, Alpine) it does not. See [Hostname resolution](platforms.md#hostname-resolution).

## `status` or `list` shows `-` where a URL should be

```text
  SERVICE  STATE    URL
  web      running  -
```

`treerig list` has the same column, one row a worktree, with the same rule.

**Fix:** `status` shows a URL only while its service is `running` (a host
route: `listening`) and the router's container is up, started by this treerig
root and serving the port the URLs name. It fetches nothing to find out.
Stderr says which of these is missing:

- `The router is stopped, so no URL loads`: run `treerig up`, which starts the router.
- `The router runs on port N, not M`: run `treerig router up`, which restarts it on the port this root is set to.
- `The router belongs to a different treerig root`: run `treerig router down`, then `treerig up`.
- `The router's state couldn't be read, so no URL is shown`: run `treerig doctor` to see why.

If stderr says nothing, the service is not `running`: `treerig status` names its
state. A service that has no `[service.<name>]` table has no URL at all. In
`list` a `-` also means that no service of the worktree is running, or that the
last `up` did not record one as routed; `list` shows the first running service's
URL and `+N more` for the others.

**Why:** a URL for a service that is not running, or behind a router that is
not, would be a link that fails. `status --json` carries the same answer: `url`
is absent (in `list --json`, `urls` is `[]`), and `router` has its `state` (`running`, `stopped` or `unknown`),
the `port` it serves and, when it is unknown or not this root's, a `detail`.

## A dev server answers 403 or "Invalid Host header"

A [host route](host-routes.md) to a dev server shows a 403 "Blocked request" page (Vite) or "Invalid Host header" (webpack-dev-server). Those are the dev server's words, not treerig's.

**Fix:** allow the worktree's hostname in the dev server's own settings, for Vite `server.allowedHosts`. [Allowed hosts](host-routes.md#allowed-hosts) has the setting for Vite, webpack-dev-server and Django.

**Why:** the router passes the worktree hostname through as the request's `Host` header, and many dev servers refuse hosts they do not know.

## Port 80 is taken

`up` or `router up` stops with:

```text
Cannot start the shared router: a port it needs is in use.
  127.0.0.1:80 (the router) is held by …; stop it, or choose another port with TREERIG_ROUTER_PORT or [router] port in …/settings.toml
```

When the container itself fails to start, the message is `The shared router failed to start. Make sure 127.0.0.1:80 is free, or choose another port with TREERIG_ROUTER_PORT or [router] port in …`.

**Fix:** stop the holder, or move the router. Put `[router]` / `port = 8080` in `~/.treerig/settings.toml`, or set `TREERIG_ROUTER_PORT=8080`. The URLs treerig prints follow the new port. See [Settings](settings.md) and [Environment variables](environment.md).

**Why:** something else listens on the router's port. The message names the holder: a container, or "another process" with what the probe saw and the command that finds it.

## A service declares no port

`up` stops with:

```text
Service web declares no port: set port in its [service.web] table, or expose one in compose.yaml.
```

**Fix:** add `port = 8080` to the `[service.web]` table, using the port the container listens on, or add `expose: ["8080"]` to the service in the Compose file. See [Writing your compose.yaml](compose.md#ports) and [Configuration](configuration.md).

**Why:** a routed service needs a port, and treerig finds none: the table sets no `port`, and the Compose service has no `expose` or `ports` entry. treerig does not read the `EXPOSE` line of the image's Dockerfile.

## The hostname answers 502 Bad Gateway

For a routed Compose service: the browser or `curl` gets `502 Bad Gateway` from its hostname, and `up` printed no error.

**Fix:** make the app listen on `0.0.0.0`, not `localhost`: [Listen on 0.0.0.0](compose.md#listen-on-0000) has the setting for common dev servers. Then check that `port` or `expose` is the port it listens on.

**Still 502?** Find which side is broken. Get the service's pinned port from `treerig status --json` (its `port` key; if there is none, run `treerig up` first), then ask it directly:

```bash
curl -i http://127.0.0.1:<pinned port>/
```

- Any response, whatever the status: the container answers, and the problem is on the router side. Run `treerig doctor` and see [A route is stale](#a-route-is-stale).
- `Failed to connect … Couldn't connect to server` (curl exit 7; older curls say `Connection refused`): the container is not running, or has exited. `treerig status` shows its state; `docker compose logs` in the worktree shows why.
- Usually `Empty reply from server` or `Recv failure: Connection reset by peer`: the port is published but the app inside does not answer on it. The app is probably bound to localhost, or `port` is not the port it listens on.

**Why:** the router reaches a service at its pinned `127.0.0.1` port and answers 502 when nothing there accepts the request. The usual cause is a server bound to localhost inside its container, which Docker's published port cannot reach. See [Writing your compose.yaml](compose.md#ports).

For a host route or a shared service's web UI, see [Host routes](host-routes.md) and [Shared services](shared-services.md).

## A route is stale

A hostname answers with the router's own 404, or still reaches an old service, after `up`, `down` or `remove`. `treerig doctor` reports:

```text
web.feature-login.acme.localhost: the router answers 404 for it after 6 s but its target does not, so the route is not loaded; its route file may be missing or not valid
```

**Fix:** run `treerig up` or `treerig router up`, which repair a route file that disagrees with its worktree's registration. If that does not help, make the router reread every route file. This stops routing for every worktree on this Docker daemon, whichever treerig root started the router, until it restarts (see [Router ownership](routing.md#router-ownership)): `treerig router down`, then `treerig router up`.

**Why:** a route file can disagree with its registration, for instance after a port was reused. On Docker Desktop for macOS, the file-sharing layer can also miss the change that updates a route file, so the router keeps routing what the file no longer says. See [Docker Desktop file sharing](platforms.md#docker-desktop-file-sharing-and-the-file-provider).

## A lock is held

A command prints, and keeps waiting:

```text
Waiting for the worktree feature-login lock. …
```

Or it gives up with `Another process holds the worktree feature-login lock. …`.

**Fix:** wait for the holder to finish, or stop it as the message says (`kill <pid>`). If it is stopped with Ctrl-Z, resume it with `kill -CONT <pid>`. If the holder died, the next command to take the lock checks that and recovers it by itself. To clear a lock on demand, run `treerig worktree unlock <slug>`; it refuses unless the holder is provably gone. See [Lock recovery](lock-recovery.md).

**Why:** another treerig command is working on the same worktree, registry or router, or a command that was killed left a `docker` child holding the lock. The message says who holds it, for how long, and what to do. See [Locks](concepts.md#locks).

## Refusing to use state from a newer treerig

A command stops with a line like:

```text
Refusing to use the control home …: it is format 3, written by a newer treerig, and this build reads format 2. Upgrade treerig, then run this again.
```

The same sentence follows `Refusing to touch the container …` and similar openings.

**Fix:** upgrade the treerig you are running, or run the newer one. Do not delete the state to get past the message. See [Stored-state format](settings.md#stored-state-format).

**Why:** something on this machine, a stored file or a Docker resource, was written by a newer treerig than the one you ran, perhaps from another checkout or a different install. This build does not read, repair, rewrite or delete it.

## A treerig root or `settings.toml` is not private to you

A command stops with one of:

```text
Refusing to use /srv/shared/treerig as TREERIG_HOME: it can be written by its group or others (mode 0775), so another user could swap or plant what treerig keeps there. Run chmod go-w '/srv/shared/treerig', or point TREERIG_HOME elsewhere.
Refusing to use /home/you/.treerig as TREERIG_HOME: it is owned by uid 0, not by you (uid 1000), so root could swap what treerig keeps there. An earlier run through sudo leaves a root so. Point TREERIG_HOME at a directory you own; a new root starts empty. Do not change this one's owner back: that would make all it holds yours, a teardown pin among them, without checking any of it.
Refusing to use /srv/team/treerig as TREERIG_HOME: it is owned by uid 1001, not by you (uid 1000), so its owner could swap or plant what treerig keeps there. Point TREERIG_HOME at a directory you own; a new root starts empty. Do not take this one over: what it holds is its owner's.
Refusing to use /home/you/.treerig as TREERIG_HOME: it is owned by uid 1000, not by you (uid 0), so its owner could swap what treerig keeps there. If you are running treerig through sudo, run it as yourself, or point TREERIG_HOME at a directory you own.
Refusing to use /srv/shared/treerig as TREERIG_HOME: it can be written by its group or others (mode 0775, owned by uid 1001), so another user could swap or plant what treerig keeps there. Point TREERIG_HOME at a directory you own.
Refusing to use /tmp as TREERIG_HOME: it is a shared directory (mode 1777, owned by uid 0), so another user could plant files in it that treerig reads. Point TREERIG_HOME at a private directory of your own inside it, such as /tmp/treerig-1000.
Refusing to read /home/you/.treerig/settings.toml: it can be written by its group or others (mode 0664), so another user could have changed what treerig would act on. If you wrote it, check that it says only what you wrote, then run chmod go-w '/home/you/.treerig/settings.toml'; otherwise delete it.
```

**Fix:** What to do depends on the message.

- A mode with no owner shown, on the root (the first line): run the `chmod go-w` command it gives. A root you made by hand under a umask of 002 is `0775`, and this fixes it. If the same mode shows after the chmod, the file system does not keep modes (some network and shared-folder mounts report every file as `0777`): point `TREERIG_HOME` at a directory on a local disk.
- Owned by root, as yourself (the second line): an earlier run through `sudo` usually leaves the root so. Point `TREERIG_HOME` at a directory you own. A new root starts empty: the worktrees registered in the old one are not seen from it. Do not chown the old root to yourself: a directory inside it may have been writable by another user even while the root was not, so its history does not vouch for what it holds, and anything planted in it, a teardown pin and the binary it names among them, would then pass treerig's own checks.
- Owned by another user (the third line): point `TREERIG_HOME` at a directory you own. Do not chown it to yourself: that user could have planted anything in it, a teardown pin and the binary it names among them, and taking those over makes them pass treerig's own checks.
- An owner, as uid 0 (the fourth line): you are running treerig through `sudo`. Run it as yourself, or, where that is not possible (in a container, say), point `TREERIG_HOME` at a directory you own.
- A mode and an owner (the fifth line): another user's directory that others can write. Do not chmod it; point `TREERIG_HOME` at a directory you own.
- A shared directory (the sixth line, a directory anyone can write, as `/tmp` is): do not chown or chmod it. Point `TREERIG_HOME` at a private directory of your own inside it, as the message says; treerig creates it owner-only when it is missing.
- A `settings.toml` written under a umask of 002 is `0664`: another user could have changed it, so check that it says only what you wrote, then run `chmod go-w` on it.
- A `settings.toml` owned by another user: delete it if you did not write it. If you did, check what it says before you change its owner back to you with `sudo chown "$USER"`.
- A `settings.toml` that is a symbolic link or not a regular file: replace it with a regular file of your own. Delete one you did not write; treerig then uses its defaults.

**Why:** a user who can write the treerig root, or a file in it, can change what treerig reads from it after treerig has checked a path: the settings, the router's state, the control home, the backups and what a backup hook writes into its bundle. The sticky bit, as `/tmp` has it, stops other users removing your entries but not creating new ones, such as a `settings.toml` that sets the router's port. A file another user made while the root was writable stays theirs after you fix the root, so `settings.toml` is checked too. See [Settings](settings.md) and [Trust model](trust-model.md).

## No treerig.toml in this repository

A command stops with one of:

```text
No treerig.toml in this repository. Run 'treerig init' at its root, or pass --config <path>.
This directory is not in a Git repository, so no treerig.toml is searched for. Run 'treerig init' in a repository, or pass --config <path>.
```

**Fix:** run `treerig init` at the repository's root, or pass `--config <path>` naming the file. Outside a repository, `--config` is the only way: `config validate` and `config show` need it there. The annotated example, `treerig.example.toml`, is at <https://github.com/sofired/treerig/blob/main/treerig.example.toml>.

**Why:** treerig looks for `treerig.toml` from the working directory up to the root of the repository (the nearest directory with a `.git` entry) and no further, so a nested repository, a submodule or a linked worktree never uses an outer project's file, and a file above several repositories is not found. A directory named `treerig.toml` is skipped, a source tree with no `.git` (a tarball, a `git archive`) counts as no repository, and a bare repository does too unless a directory above it has a `.git`. See [Where treerig finds it](configuration.md#where-treerig-finds-it).

## `remove` refuses to run

`remove` stops before it touches anything. A release build never does this
for a missing pin: it removes with itself. A development build, one built from
source or a snapshot, refuses without a pinned teardown binary:

```text
[treerig] ERROR: Refusing to remove this worktree: this is a development build (0.0.0-dev), which may carry a branch's code, and no teardown binary is pinned. A development build removes only with a pinned one (a release build needs none).
  Pin the latest release: `treerig teardown pin --latest`
  or a treerig you trust: `treerig teardown pin --file <a treerig you trust> --sha256 <its sha256> --release <a label>`
  (`treerig teardown pin --help` explains both). To remove with this build's own code while you work on removal itself, add `--dev-teardown`. Nothing was removed.
```

**Fix:** use a release build, or pin a treerig build once and run the removal again.

1. With cosign 3.0.0 or newer on your `PATH`: `treerig teardown pin --latest`, which pins the newest release that is not a pre-release.
2. Without cosign: verify a download by hand ([Verifying a download](install.md#verifying-a-download)), then `treerig teardown pin --file ./treerig --sha256 "$(sha256sum treerig | cut -d' ' -f1)" --release my-build` (on macOS, `shasum -a 256 treerig | cut -d' ' -f1` for the digest).

`treerig teardown status` says whether the pin is intact and whether removal will run it; `treerig doctor` has a line for it. See [Teardown pin](teardown-pin.md).

A pin that exists is used by every build, release builds included, so the same opening, with another reason, covers:

- a stored binary that is missing or has other bytes: pin it again with the command the message gives;
- a pin of a newer format, or one treerig did not write: delete `<control home>/teardown/` and pin again;
- a pin with no binary for this platform: pin one for this machine;
- a control home inside a git work tree, or a pin store you do not own or that others can write: the message names the path; move `TREERIG_HOME` (or `TREERIG_CONTROL_HOME`, if you set it) to a directory that is not inside a git work tree, and fix the owner and mode, delete `<control home>/teardown/` and pin again, or move the control home to a local filesystem (`sudo treerig remove` also refuses once a pin exists: run it as yourself);
- `could not run the pinned teardown binary … (permission denied)`: the control home is probably on a `noexec` filesystem; remount it with `exec`, or move it with `TREERIG_CONTROL_HOME`;
- `… (no such file or directory)` on Linux, with a note that `/proc` is not available: mount `/proc`, or run treerig where `/proc` is available.

**Why:** a development build may carry code from a branch, so removal runs only a build you verified once. A pin you made is honoured by every build, so that you can keep removal on a build you checked. `--dev-teardown` removes with the build you invoked, for work on removal itself, and warns on every run.

## `remove` cannot delete a directory

`remove` stops with:

```text
Could not delete … (first refusal: …). Some of its files are most likely owned by another user — written by a container running as a different uid. Take ownership back, for example with

  docker run --rm --network none -v …:/d <image> sh -c "chown -R 1000:1000 /d && chmod -R u+rwX /d"

then run 'treerig remove' again to finish.
```

**Fix:** run the `docker run` command it prints, then run `treerig remove` again. It finishes the removal.

**Why:** a container that runs as another uid, such as `postgres`, took ownership of files in a bind-mounted directory, and you cannot delete them. Use a named volume for data such a service writes. See [Bind mounts on Linux](platforms.md#bind-mounts-on-linux).

## A worktree reads `unknown`, `directory missing` or `removing`

`treerig status`, `treerig list` and the overview use the same
[state words](state-words.md). Three of them mean something is wrong with what
treerig looks at, not with your services:

- **`unknown`** names its cause (on stderr in the text forms, as `hint` in
  `--json`). `Docker is not available: …` (or `Docker didn't answer: …`) means start
  Docker, or fix the socket it names, and run the command again. `Compose
  couldn't read this worktree: …` means Docker is fine and Compose is not:
  fix the Compose file, or upgrade Compose. `Its parent directory is missing or empty:
  is the volume mounted?` means the worktree's directory is gone, or the volume
  it lives on is not mounted: mount it, or remove the worktree if it is really
  gone. `Git's records for it are damaged: 'git worktree repair' may fix them.`
  means the directory is there but Git has lost track of it. `Git has it
  locked, …` means `git worktree lock` protects an entry whose directory is
  absent: connect the drive, or `git worktree unlock` it once it is gone. `treerig
  couldn't check it: …` names a permission or Git error to fix first.
- **`directory missing`** means Git no longer has the worktree's directory and
  the directory's parent is intact, so treerig is sure. `treerig remove
  <slug>` removes what it left behind. If you moved the directory without `git
  worktree move`, run `git worktree repair` from it first.
- **`removing`** means a `remove` started and did not finish (it was
  interrupted, or a network was still in use). Run `treerig remove
  <slug>` again to finish it. To keep the worktree instead, run `treerig up`
  there, which calls the removal off. A removal run by a 0.1.x pinned teardown
  binary leaves no such sign.

## `doctor` reports a failure

`treerig doctor` ends with this on stderr, and exits 1 (or with the `verify` hook's own code when that hook failed):

```text
[treerig] ERROR: 2 check(s) failed.
```

Every check is one line marked `ok`, `warn`, `fail` or `skip`. Without Docker on `PATH`, for example:

```text
  fail  Docker Engine   the `docker` command is not on PATH; is Docker installed?
  skip  Docker Compose  needs the `docker` command
```

**Fix:** fix what the `fail` line names, then run `treerig doctor` again. To read the result from a script, use `treerig doctor --json` and select by check id. See [Doctor](doctor.md).

**Why:** the `fail` lines say what is wrong. A `skip` means the check needed something that failed.

## Rootless or remote Docker is refused

`up` or `router up` stops with:

```text
Rootless Docker is not supported yet (#121): its host network is RootlessKit's, not this machine's, so the proxy could not reach your services. Use a rootful Docker Engine, Docker Desktop or OrbStack.
```

A remote daemon is refused too, with `treerig routes through a proxy that reaches your services on this machine's loopback, so it needs a Docker daemon on this machine, but Docker is at …`.

**Fix:** use a rootful Docker Engine on this machine, Docker Desktop or OrbStack. For a remote daemon, unset `DOCKER_HOST` or switch `docker context` to a local socket. See [Platform notes](platforms.md#rootless-docker).

**Why:** the router reaches your services over this machine's loopback, which a rootless or remote daemon does not share with you.

## Git is too old

`list` warns `Git could not list the worktrees of …`, quoting Git's own refusal, ``error: unknown switch `z'``, and shows those worktrees' states as `unknown`. Other commands that need the worktree list, such as `remove`, stop with that error. `treerig doctor` shows a failing line for Git:

```text
  fail  Git  2.34.1; 2.36 or newer is needed
```

**Fix:** update Git; `git --version` shows what you have. Ubuntu 22.04's own Git is 2.34: [Git version](platforms.md#git-version) says how to get a newer one. If the `doctor` line says `could not read a version from …` instead, Git answered with output treerig could not parse; run `git --version` to see it.

**Why:** treerig finds a repository's worktrees with `git worktree list --porcelain -z`, and Git added `-z` in 2.36. An older Git refuses it.

## Docker Compose is too old

`treerig doctor` shows a failing line for Docker Compose:

```text
  fail  Docker Compose  2.20.3; 2.24.6 or newer is needed
```

**Fix:** update Docker Compose; `docker compose version` shows what you have. If the line says `could not read a version from …` instead, Compose answered with output treerig could not parse; run `docker compose version --short` to see it. The 2.24.6 floor is stated in [Getting started](getting-started.md).

**Why:** Compose is older than 2.24.6, the oldest version treerig is tested with. Earlier versions keep only one of the router's two `treerig-loopback` entries (IPv4 and IPv6), so a route reaches `::1` only and your service answers 502.

## A pinned port is held

`up` stops with:

```text
Cannot start: a routed service's pinned loopback port is in use.
  api: 127.0.0.1:20417 is held by another process: binding it failed (address already in use); find it with: ss -ltnp 'sport = :20417'
Stop what holds it, or run 'treerig up --reallocate-port <service>' to give the service another port.
```

**Fix:** stop the holder, or run `treerig up --reallocate-port api` to give that service a new port. See [Ports](routing.md#ports).

**Why:** something else took the port treerig pinned for the service: another treerig worktree, a container (named in the message), or another process. For another process the message also says what the probe saw: `binding it failed (address already in use)`, `connecting to it succeeded`, or the system's own text for any other error. `binding it failed (permission denied)` means the system refused treerig the bind, not that another process holds the port. `up` proves a container is the worktree's own by its labels, never by its name.

## `up` prints no Docker Compose output

`up`, `down`, `router down`, `shared up` and the other commands that run `docker
compose up` or `down` print a few lines of their own and leave out Compose's
progress (`Container web  Started`). A failure still quotes the last 50 lines of
what Compose said.

**Fix:** add `-v`: `treerig up -v`. Compose's output is then shown as it writes
it, on stderr, and each Docker command treerig runs is listed with treerig's own
arguments only. A hook's own output is always shown, on stderr. To see the
stack trace behind a failure, set `TREERIG_DEBUG=1` instead.

In CI, run with `-v` when a job fails and you need Compose's output. treerig's
own `-v` lines hide environment variable and secret values, but Compose's
transcript is shown as Compose wrote it and is not redacted, so a job log that
is public can carry a secret that Compose or a container printed.
