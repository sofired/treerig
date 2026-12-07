## What and why

<!-- What this changes and why. Link the issue: "Closes #123". -->

## How it was checked

<!-- The checks you ran (see "Go" in CONTRIBUTING.md) and what they printed.
Say if you ran the Docker integration suites. -->

## Checklist

- [ ] One concern per pull request, with a conventional-commit title (`feat(runtime): …`, `fix(locks): …`, `docs: …`).
- [ ] Under 1,500 changed lines and 100 files, tests, goldens and docs included (CONTRIBUTING.md, "Pull request size").
- [ ] A user-visible change adds its line to `docs/upgrading-to-1.0.md` and `CHANGELOG.md` (until #241 and #246 create them, puts the line in the description), or the description says "No user-visible change".
- [ ] Anything that removes a resource proves it owns it by its labels, never by its name.
- [ ] No storage name in `internal/brand` changed without a migration.
- [ ] The README, `docs/` and `CONTRIBUTING.md` match any behaviour this changes.
- [ ] A golden file under `internal/cli/testdata` that changed is a reviewed, intended output change.
