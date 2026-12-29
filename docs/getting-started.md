# Getting started

Write a `treerig.toml`, bring a worktree up, and see what `up` creates. The
[Glossary](glossary.md) defines the terms used here and on the other pages.
Writing the Compose file first? [Writing your compose.yaml for treerig](compose.md)
says how to expose a port and which variables it can use.

Not installed yet? `brew install sofired/tap/treerig`, or see [Install](install.md).
That page also covers [updating](install.md#updating) and
[uninstalling](install.md#uninstalling).

## Write a `treerig.toml`

treerig needs Git 2.36 or newer and Docker Compose 2.24.6 or newer. `treerig
doctor` checks both; `git --version` and `docker compose version` show what you
have. From the root of your repository,
`treerig init` writes a starter `treerig.toml` there (the file is commented, names
your Compose file, and opens with the schema directive described under
[Editor support](configuration.md#editor-support)); it refuses to replace one that exists.
Or write the file yourself and commit it at the root:

```toml
[project]
name   = "acme"
domain = "acme.localhost"          # worktrees route as <slug>.acme.localhost

[compose]
file = "docker/compose.yaml"

[service.api]                      # a service is a table named by its Compose service
                                   # (no subdomain: routes at the worktree host root)
[service.api.index]
label   = "API"
purpose = "REST surface"

[service.mail]
subdomain = "mail"                 # mail.<slug>.acme.localhost

[hooks]
prepare = "./scripts/migrate.sh"   # services healthy, nothing seeded
seed    = "./scripts/seed.py"      # only after prepare exits zero
verify  = "./scripts/check.sh"     # run by doctor; exit 0 means healthy
backup  = "./scripts/backup.sh"    # treerig backup [dir]: writes a bundle into dir, or under the treerig root
restore = "./scripts/restore.sh"   # treerig restore: loads one back

[hooks.timeout]                    # optional: no entry, no limit
prepare = "30m"                    # a hung migration fails `up` after half an hour
verify  = "2m"                     # and a hung check fails `doctor` after two minutes

[commands]
plan = "./scripts/keycloak.sh plan"   # on demand, with `treerig run plan`
```

## Bring a worktree up

With the file in place, check it, bring the worktree up, and see where it runs:

```bash
treerig config validate   # parse and check the file
treerig up                # register this worktree, start its services, run prepare (+ seed the first time)
treerig status            # this worktree's state, each service's, and its URLs while its services run
treerig down              # stop it; data is kept
```

When you are done with a worktree, `treerig remove` tears it down, and
`treerig doctor` checks the setup. Each command's flags, streams and exit codes
are in the [command reference](reference.md).

`up`, `down` and the other commands that start or stop things say what happened
in a few lines on stderr. Add `-v` to see Docker Compose's own progress and each
Docker command treerig runs; a hook's output is always shown, on stderr.

A release build (Homebrew, the install script, a package or an archive) removes
with itself, so there is nothing to set up. A development build (one built from
source, which may carry a branch's code) removes only with a pinned teardown
binary: `treerig teardown pin --latest` pins the newest release. See
[Teardown pin](teardown-pin.md).

`up` runs the branch's own build and hooks. Read [Trust model](trust-model.md)
before bringing up a branch you did not write.

## What `up` creates

`up` starts the Compose project under a name derived from the worktree's UUIDs
and labels the containers, networks, images and named volumes it creates for
the worktree with its [ownership labels](concepts.md#ownership-labels). The
anonymous volumes an image declares get none, so `remove` leaves them.
Your Compose file is never asked to add them: a generated override file does
it, and also publishes each routed service's pinned port. The Compose file sees
the variables listed in
[Writing your compose.yaml](compose.md#variables-you-can-use), so
`${TREERIG_WORKTREE_HOME}` works in a bind mount exactly as it does in a seed
script. See [Environment variables](environment.md).

## Next steps

- [`treerig.example.toml`](../treerig.example.toml) is a full annotated example,
  and [Configuration](configuration.md) lists every key.
- [Writing your compose.yaml for treerig](compose.md) covers the variables your
  Compose file can use, ports, and what treerig refuses.
- [The hook contract](hooks.md) specifies `prepare`, `seed`, `verify`, `backup`
  and `restore`.
- [Routing](routing.md) explains pinned ports and the shared router;
  [Shared services](shared-services.md) and [Host routes](host-routes.md) cover
  a mail catcher for the whole repository and a dev server on the host.
- [Worktrees](worktrees.md) covers development sessions, removing a worktree
  and renaming one.
- Something not working? See [Troubleshooting](troubleshooting.md).
