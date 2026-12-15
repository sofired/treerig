package cli_test

// Golden corpus for the CLI's parsing, help and top-level error reporting.
// Every fixture under testdata/golden/<name>/ (stdout, stderr, exit) is a
// plain, hand-maintained corpus: update one by hand, or by running this
// file's own TestGolden with -update (see the flag's own doc comment), after
// a change to the command tree, help wording or an error message — the same
// way any other testdata file in this repository is updated. Either way,
// review every diff yourself: -update writes whatever cli.Main happened to
// produce, not what it should have.
//
// help-route*, bare-route, complete-route and the err-*-route* cases pin
// `route add|rm|ls` (#6).
//
// help-init, help-cmd-init, complete-init*, err-excess-arguments-init,
// err-unknown-command-near-init and init-config-flag pin `init` (#9).
//
// help-shared*, bare-shared, complete-shared* and the err-*-shared* cases pin
// `shared up|down|status` (#123); help-worktree-unlock also shows `--shared`.
//
// help-worktree, help-worktree-short, help-worktree-unlock,
// help-cmd-worktree, help-cmd-worktree-remove, help-cmd-worktree-list and
// bare-worktree show `worktree unlock --registry`/`--router` (#21). help-run,
// help-cmd-run and the err-run-* and run-* cases pin `run` (#94); help-dev and
// help-cmd-dev pin `dev` (#5).
//
// help-teardown*, help-cmd-teardown*, bare-teardown, complete-teardown*,
// teardown-pin-release and the err-*teardown* cases pin `teardown pin` (--file,
// --release, --latest) and `teardown status` (#85). The cases that run them
// against a scratch home are in teardown_golden_test.go.
//
// help-worktree-rename, help-cmd-worktree-rename, complete-worktree-rename-slug
// and the err-*-rename cases pin `worktree rename` (#11); the other worktree
// goldens list it.
//
// help-status, status-missing-file, complete-status-flags and
// err-excess-arguments-status pin `status [worktree]` (#203); urls-stub*, index-stub* and worktree-list-stub* pin
// the hidden stubs `urls` (#203), `index` and `worktree list` (#204) became;
// list-missing-file, help-list and complete-list-flags pin `list` (#204).
//
// help-remove, help-rm, help-cmd-remove, complete-remove-flags,
// complete-rm-flags and the err-* cases whose name contains remove or top-r
// pin the top-level `remove` and its alias `rm` (#211 step 1a), which run
// `worktree remove`'s code until step 1f turns that into a stub.
//
// help-all, help-cmd-all-status and help-help pin `help --all` (#199); the
// verbose-*, progress-*, err-progress-*, err-version-* and err-config-* cases
// and complete-root-flags pin where -v, --progress, -V and --config are
// declared: -v and --progress on every command, -V on the root only,
// --config on each command that reads treerig.toml.
//
// Every case here stays within this package's remit — parsing, help,
// suggestions and the report()/TREERIG_DEBUG-hint path — so none of them
// depend on a command's own body. Two specific exceptions are documented at
// their case below.

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/cli"
)

// update, when passed as -update to `go test`, writes each case's observed
// stdout, stderr and exit code over its committed fixture instead of
// comparing against it. It never judges whether the observed output is
// correct — that is for whoever runs it to review in the diff it leaves
// before committing the result.
var update = flag.Bool("update", false, "write golden fixtures from the observed output instead of checking them")

type goldenCase struct {
	name string
	args []string
}

var goldenCases = []goldenCase{
	// --- help: the program and every group and subcommand ---
	{"help-root-long", []string{"--help"}},
	{"help-root-short", []string{"-h"}},
	{"help-root-command", []string{"help"}},
	{"help-all", []string{"help", "--all"}},
	{"help-cmd-all-status", []string{"help", "--all", "status"}},
	{"help-help", []string{"help", "--help"}},
	{"help-init", []string{"init", "--help"}},
	{"help-config", []string{"config", "--help"}},
	{"help-config-short", []string{"config", "-h"}},
	{"help-config-validate", []string{"config", "validate", "--help"}},
	{"help-config-show", []string{"config", "show", "--help"}},
	{"help-config-schema", []string{"config", "schema", "--help"}},
	{"help-dev", []string{"dev", "--help"}},
	{"help-up", []string{"up", "--help"}},
	{"help-down", []string{"down", "--help"}},
	{"help-status", []string{"status", "--help"}},
	{"help-run", []string{"run", "--help"}},
	{"help-backup", []string{"backup", "--help"}},
	{"help-restore", []string{"restore", "--help"}},
	{"help-list", []string{"list", "--help"}},
	{"help-ls", []string{"ls", "--help"}},
	{"help-doctor", []string{"doctor", "--help"}},
	{"help-router", []string{"router", "--help"}},
	{"help-router-short", []string{"router", "-h"}},
	{"help-router-up", []string{"router", "up", "--help"}},
	{"help-router-status", []string{"router", "status", "--help"}},
	{"help-router-down", []string{"router", "down", "--help"}},
	{"help-shared", []string{"shared", "--help"}},
	{"help-shared-up", []string{"shared", "up", "--help"}},
	{"help-shared-down", []string{"shared", "down", "--help"}},
	{"help-shared-status", []string{"shared", "status", "--help"}},
	{"help-route", []string{"route", "--help"}},
	{"help-route-add", []string{"route", "add", "--help"}},
	{"help-route-rm", []string{"route", "rm", "--help"}},
	{"help-route-ls", []string{"route", "ls", "--help"}},
	{"help-worktree", []string{"worktree", "--help"}},
	{"help-worktree-short", []string{"worktree", "-h"}},
	{"help-worktree-remove", []string{"worktree", "remove", "--help"}},
	{"help-remove", []string{"remove", "--help"}},
	{"help-rm", []string{"rm", "--help"}},
	{"help-worktree-rename", []string{"worktree", "rename", "--help"}},
	{"help-worktree-unlock", []string{"worktree", "unlock", "--help"}},
	{"help-teardown", []string{"teardown", "--help"}},
	{"help-teardown-short", []string{"teardown", "-h"}},
	{"help-teardown-pin", []string{"teardown", "pin", "--help"}},
	{"help-teardown-status", []string{"teardown", "status", "--help"}},

	// --- the "help [command]" form, walking the full path given ---
	{"help-cmd-init", []string{"help", "init"}},
	{"help-cmd-config", []string{"help", "config"}},
	{"help-cmd-config-schema", []string{"help", "config", "schema"}},
	{"help-cmd-router", []string{"help", "router"}},
	{"help-cmd-shared", []string{"help", "shared"}},
	{"help-cmd-shared-down", []string{"help", "shared", "down"}},
	{"help-cmd-route", []string{"help", "route"}},
	{"help-cmd-route-add", []string{"help", "route", "add"}},
	{"help-cmd-worktree", []string{"help", "worktree"}},
	{"help-cmd-worktree-remove", []string{"help", "worktree", "remove"}},
	{"help-cmd-remove", []string{"help", "remove"}},
	{"help-cmd-list", []string{"help", "list"}},
	{"help-cmd-worktree-rename", []string{"help", "worktree", "rename"}},
	{"help-cmd-dev", []string{"help", "dev"}},
	{"help-cmd-run", []string{"help", "run"}},
	{"help-cmd-backup", []string{"help", "backup"}},
	{"help-cmd-teardown", []string{"help", "teardown"}},
	{"help-cmd-teardown-pin", []string{"help", "teardown", "pin"}},
	{"help-cmd-teardown-status", []string{"help", "teardown", "status"}},
	// "a" is not a real command, so this falls all the way back to the
	// program's own error help; "b" is never reached.
	{"help-cmd-a-b", []string{"help", "a", "b"}},
	{"help-cmd-nonexistent", []string{"help", "nonexistent"}},
	{"help-cmd-worktree-bogus", []string{"help", "worktree", "bogus"}},
	{"help-cmd-leaf-extra", []string{"help", "status", "extra"}},

	// --- version, which only the root has ---
	{"version-short", []string{"-V"}},
	{"version-long", []string{"--version"}},
	{"err-version-flag-on-subcommand", []string{"list", "-V"}},
	{"err-version-long-on-subcommand", []string{"status", "--version"}},
	{"err-version-short-in-cluster-on-subcommand", []string{"status", "-hV"}},
	{"err-version-short-before-a-cluster-on-subcommand", []string{"status", "-Vx"}},
	{"err-version-short-on-run", []string{"run", "plan", "-V"}},

	// --- -v/--verbose and --progress, the root's persistent flags: on
	// every page's Global Flags, and distinct from -V. A bare root (help,
	// exit 1) shows they parse. ---
	{"verbose-short", []string{"-v"}},
	{"verbose-long", []string{"--verbose"}},
	{"verbose-and-version", []string{"-vV"}},
	{"verbose-after-subcommand", []string{"config", "-v"}},
	{"progress-plain", []string{"--progress=plain"}},
	{"progress-auto", []string{"--progress", "auto"}},
	{"err-progress-bad-value", []string{"--progress=fancy"}},
	{"err-progress-bad-value-after-subcommand", []string{"status", "--progress", "fancy"}},
	{"err-missing-option-arg-progress", []string{"--progress"}},
	{"err-unknown-option-long-suggest-verbose", []string{"--verbos"}},
	{"err-unknown-option-long-suggest-progress", []string{"status", "--progres"}},
	{"complete-root-flags", []string{"__complete", "--"}},
	{"complete-root-short-flags", []string{"__complete", "-"}},
	{"complete-progress-values", []string{"__complete", "--progress", ""}},
	{"complete-progress-values-on-subcommand", []string{"__complete", "status", "--progress", "p"}},
	{"complete-status-flags", []string{"__complete", "status", "--"}},
	{"complete-list-flags", []string{"__complete", "list", "--"}},
	{"complete-ls-flags", []string{"__complete", "ls", "--"}},

	// --- bare groups: help to stderr, exit 1 ---
	{"bare-root", nil},
	{"bare-config", []string{"config"}},
	{"bare-router", []string{"router"}},
	{"bare-route", []string{"route"}},
	{"bare-shared", []string{"shared"}},
	{"bare-worktree", []string{"worktree"}},
	{"bare-teardown", []string{"teardown"}},

	// --- shell completion: the scripts themselves are cobra's, so only the
	// group, one shell's help and the requests a script sends are pinned ---
	{"bare-completion", []string{"completion"}},
	{"help-completion-zsh", []string{"completion", "zsh", "--help"}},
	{"err-unknown-command-in-completion-group", []string{"completion", "tcsh"}},
	{"complete-root", []string{"__complete", ""}},
	{"complete-help-flags", []string{"__complete", "help", "--"}},
	{"complete-config-flag-on-router", []string{"__complete", "router", "up", "--"}},
	{"complete-init", []string{"__complete", "init", ""}},
	{"complete-init-flags", []string{"__complete", "init", "--"}},
	{"complete-config", []string{"__complete", "config", ""}},
	{"complete-route", []string{"__complete", "route", ""}},
	{"complete-route-add-flags", []string{"__complete", "route", "add", "--"}},
	{"complete-route-rm-no-config", []string{"__complete", "route", "rm", "--config", "/nonexistent-treerig-config-x7z.toml", ""}},
	{"complete-route-rm-name-given", []string{"__complete", "route", "rm", "web", ""}},
	{"complete-shared", []string{"__complete", "shared", ""}},
	{"complete-shared-down-flags", []string{"__complete", "shared", "down", "--"}},
	{"complete-shared-up-no-config", []string{"__complete", "shared", "up", "--config", "/nonexistent-treerig-config-x7z.toml", ""}},
	{"complete-worktree", []string{"__complete", "worktree", ""}},
	{"complete-teardown", []string{"__complete", "teardown", ""}},
	{"complete-teardown-pin-flags", []string{"__complete", "teardown", "pin", "--"}},
	{"complete-teardown-pin-file", []string{"__complete", "teardown", "pin", "--file", ""}},
	{"complete-teardown-pin-release", []string{"__complete", "teardown", "pin", "--release", ""}},
	{"complete-teardown-status-flags", []string{"__complete", "teardown", "status", "--"}},
	{"complete-worktree-rename-slug", []string{"__complete", "worktree", "rename", ""}},
	{"complete-worktree-remove-flags", []string{"__complete", "worktree", "remove", "--"}},
	{"complete-remove-flags", []string{"__complete", "remove", "--"}},
	{"complete-rm-flags", []string{"__complete", "rm", "--"}},
	{"complete-no-descriptions", []string{"__completeNoDesc", "router", ""}},
	{"complete-config-file", []string{"__complete", "status", "--config", ""}},
	{"complete-backup-directories", []string{"__complete", "backup", ""}},
	{"complete-backup-after-directory", []string{"__complete", "backup", "out", ""}},
	{"complete-restore-directories", []string{"__complete", "restore", ""}},
	{"complete-run-config-missing", []string{"__complete", "run", "--config", "/nonexistent-treerig-config-x7z.toml", ""}},

	// --- unknown command, with and without a suggestion ---
	{"err-unknown-command-far", []string{"nonsense"}},
	{"err-unknown-command-near-status", []string{"stat"}},
	{"err-unknown-command-near-router", []string{"rooter"}},
	{"err-unknown-command-near-worktree", []string{"wroktree"}},
	// No suggestion: cobra never suggests the help command itself.
	{"err-unknown-command-near-help", []string{"helo"}},
	{"err-unknown-command-near-down", []string{"dow"}},
	{"err-unknown-command-near-init", []string{"inti"}},
	{"err-unknown-command-in-group", []string{"worktree", "bogus"}},
	{"err-unknown-command-in-route", []string{"route", "ad"}},
	{"err-route-add-no-name", []string{"route", "add", "--port", "5173"}},
	{"err-route-add-two-names", []string{"route", "add", "web", "api", "--port", "5173"}},
	{"err-route-add-no-port", []string{"route", "add", "web"}},
	{"err-route-rm-no-name", []string{"route", "rm"}},
	{"err-unknown-option-route-add", []string{"route", "add", "web", "--prt", "5173"}},
	{"err-excess-arguments-route-ls", []string{"route", "ls", "now"}},
	{"route-ls-missing-file", []string{"route", "ls", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-unknown-command-in-shared", []string{"shared", "dwon"}},
	{"err-unknown-option-shared-up", []string{"shared", "up", "--recrate"}},
	{"err-excess-arguments-shared-status", []string{"shared", "status", "now"}},
	{"shared-up-missing-file", []string{"shared", "up", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-unknown-command-in-config-group", []string{"config", "nonexistentSub"}},
	{"err-unknown-command-in-teardown", []string{"teardown", "pn"}},
	{"err-unknown-command-near-teardown", []string{"teardwn"}},
	{"err-unknown-option-teardown-pin", []string{"teardown", "pin", "--fil", "x"}},
	{"err-excess-arguments-teardown-pin", []string{"teardown", "pin", "extra"}},
	{"err-excess-arguments-teardown-status", []string{"teardown", "status", "extra"}},
	{"err-teardown-pin-no-source", []string{"teardown", "pin"}},
	{"err-teardown-pin-sha256-without-file", []string{"teardown", "pin", "--sha256", "0000000000000000000000000000000000000000000000000000000000000000", "--release", "1.0.0"}},
	{"err-teardown-pin-release-and-latest", []string{"teardown", "pin", "--release", "1.0.0", "--latest"}},
	{"err-teardown-pin-latest-with-file", []string{"teardown", "pin", "--latest", "--file", "treerig"}},
	{"err-teardown-pin-release-not-a-version", []string{"teardown", "pin", "--release", "my-build"}},
	// --release is the pin's own flag, not the root's -V/--version: a version
	// reaches the command (which, under Main, has no way to download) rather
	// than printing treerig's version.
	{"teardown-pin-release", []string{"teardown", "pin", "--release", "1.0.0"}},
	{"err-teardown-pin-no-sha256", []string{"teardown", "pin", "--file", "treerig"}},
	{"err-teardown-pin-no-release", []string{"teardown", "pin", "--file", "treerig", "--sha256", "0000000000000000000000000000000000000000000000000000000000000000"}},
	{"err-teardown-pin-bad-sha256", []string{"teardown", "pin", "--file", "treerig", "--sha256", "abc", "--release", "x"}},
	{"err-teardown-pin-bad-release", []string{"teardown", "pin", "--file", "treerig", "--sha256", "0000000000000000000000000000000000000000000000000000000000000000", "--release", "a/b"}},
	{"err-missing-option-arg-teardown-file", []string{"teardown", "pin", "--file"}},

	// --- unknown option, with and without a suggestion, short and long ---
	{"err-unknown-option-long", []string{"--frobnicate"}},
	{"err-unknown-option-long-suggest", []string{"--hepl"}},
	{"err-unknown-option-long-suggest-nested", []string{"list", "--al"}},
	{"err-unknown-option-long-suggest-domain", []string{"worktree", "remove", "--domai", "foo"}},
	{"err-unknown-option-long-suggest-remove-domain", []string{"remove", "--domai", "foo"}},
	{"err-unknown-option-long-suggest-unlock", []string{"worktree", "unlock", "--holder-unverifable"}},
	{"err-unknown-option-short", []string{"-x"}},
	{"err-unknown-option-short-nested", []string{"list", "-x"}},
	{"err-unknown-option-short-leaf", []string{"worktree", "remove", "-x"}},
	{"err-unknown-option-short-remove", []string{"remove", "-x"}},
	// "-hx": pflag reads a clustered short flag left to right, so "-h"
	// itself is recognised before "x" is found not to be — the shorthand
	// cluster fails on "x", not on the flag as a whole.
	{"err-unknown-option-short-combo", []string{"-hx"}},

	// --- missing option argument ---
	{"err-missing-option-arg-config", []string{"status", "--config"}},
	{"err-missing-option-arg-domain", []string{"worktree", "remove", "--domain"}},
	{"err-missing-option-arg-label-namespace", []string{"worktree", "remove", "--label-namespace"}},
	{"err-missing-option-arg-remove-domain", []string{"remove", "--domain"}},
	{"err-missing-option-arg-remove-label-namespace", []string{"rm", "--label-namespace"}},

	// --- run: anything but the name before "--" is refused, however it is
	// spelled; the arguments after "--" are the command's own ---
	{"err-restore-no-directory", []string{"restore"}},
	{"err-excess-arguments-backup", []string{"backup", "one", "two"}},
	{"err-excess-arguments-restore", []string{"restore", "one", "two"}},
	{"err-run-args-before-dash", []string{"run", "plan", "extra"}},
	{"err-run-flag-shorthand", []string{"run", "plan", "-auto-approve"}},
	{"err-run-flag-long", []string{"run", "plan", "--var=x"}},
	{"err-run-flag-before-name", []string{"run", "--var", "x", "plan"}},
	{"err-run-args-before-dash-and-after", []string{"run", "plan", "extra", "more", "--", "-auto-approve"}},

	// --- too many arguments ---
	{"err-missing-argument-rename", []string{"worktree", "rename"}},
	{"err-excess-arguments-rename", []string{"worktree", "rename", "a", "b"}},
	{"err-excess-arguments-remove-one", []string{"worktree", "remove", "foo", "bar"}},
	{"err-excess-arguments-remove-two", []string{"worktree", "remove", "a", "b", "c"}},
	{"err-excess-arguments-top-remove", []string{"remove", "foo", "bar"}},
	{"err-excess-arguments-top-rm", []string{"rm", "a", "b", "c"}},
	{"err-excess-arguments-status", []string{"status", "one", "two"}},
	{"err-excess-arguments-init", []string{"init", "extra"}},
	{"err-excess-arguments-dev", []string{"dev", "extra"}},
	{"err-excess-arguments-config-schema", []string{"config", "schema", "extra"}},
	{"err-excess-arguments-router-down", []string{"router", "down", "now", "please"}},

	// --- option-scanning edge cases ---
	// "-Vextra": pflag reads a clustered short flag left to right too, the
	// same as "-hx" above — "-V" is consumed, then the cluster fails on "e",
	// exit 1 to stderr rather than printing the version, exit 0 to stdout.
	{"combo-version-short-suffix", []string{"-Vextra"}},
	// --config belongs to each command that reads treerig.toml, so it is
	// recognised anywhere after that command's name, and nowhere else: not
	// before it, and not on a command that reads none.
	{"config-after-subcommand-help", []string{"list", "-h"}},
	{"config-inline-equals", []string{"config", "validate", "--config=/nonexistent-treerig-config-x7z.toml"}},
	// Cobra finds the command by skipping a flag it does not know, and the
	// command then parses the whole argument list, so --config ahead of a
	// command that takes it still works. These pin that flag stripping, not a
	// feature: the root itself has no --config.
	{"config-before-command", []string{"--config", "/nonexistent-treerig-config-x7z.toml", "config", "validate"}},
	{"err-config-before-command-that-takes-none", []string{"--config", "/nonexistent-treerig-config-x7z.toml", "init"}},
	// An unknown command is the mistake there, not the flag: it is reported as
	// it is without --config, with cobra's suggestions.
	{"err-config-and-unknown-command", []string{"--config", "/nonexistent-treerig-config-x7z.toml", "bogus"}},
	{"err-config-and-misspelt-command", []string{"--config", "/nonexistent-treerig-config-x7z.toml", "stauts"}},
	{"err-config-and-a-word-after-double-dash", []string{"--config", "/nonexistent-treerig-config-x7z.toml", "--", "stauts"}},
	{"err-unknown-flag-and-its-value", []string{"--bogus", "value"}},
	{"err-config-and-no-command", []string{"--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-config-on-group", []string{"route", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-config-on-router-status", []string{"router", "status", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-config-on-teardown-pin", []string{"teardown", "pin", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-config-on-completion", []string{"completion", "bash", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-config-on-router", []string{"router", "down", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-config-on-teardown-status", []string{"teardown", "status", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"err-config-on-config-schema", []string{"config", "schema", "--config", "/nonexistent-treerig-config-x7z.toml"}},

	// --- cases that reach an actual command body, to prove --config really
	// reaches commands.Env.ConfigPath for each of them. Their exact wording
	// belongs to that command's own tests, not this one; they are included
	// here because the path is a literal, fixed argument (not derived from
	// a temp directory or the test's own cwd), so the output stays
	// deterministic across machines —
	// unlike, say, these same commands run with no --config at all, whose
	// "no treerig.toml" message would embed wherever this repository happens
	// to be checked out. ---
	// init declares no --config, so the flag is refused at parse time, before
	// it looks at Git or the filesystem, and this case writes nothing,
	// wherever the tests run. The cases that reach the
	// write (a fresh repository, an existing treerig.toml, no repository) need a
	// directory of their own and live in TestInit and the streams contract.
	{"init-config-flag", []string{"init", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"config-validate-missing-file", []string{"config", "validate", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"config-show-missing-file", []string{"config", "show", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"list-missing-file", []string{"list", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"status-missing-file", []string{"status", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	// urls is a hidden stub (#203): flag parsing is off, so each of these gets
	// the pointer and not a flag error.
	{"urls-stub", []string{"urls"}},
	{"urls-stub-json", []string{"urls", "--json"}},
	{"urls-stub-help", []string{"urls", "--help"}},
	{"urls-stub-config", []string{"urls", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	// index and worktree list are hidden stubs the same way (#204).
	{"index-stub", []string{"index"}},
	{"index-stub-json", []string{"index", "--json"}},
	{"index-stub-help", []string{"index", "--help"}},
	{"index-stub-config", []string{"index", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"worktree-list-stub", []string{"worktree", "list"}},
	{"worktree-list-stub-json", []string{"worktree", "list", "--json"}},
	{"worktree-list-stub-all", []string{"worktree", "list", "--all"}},
	{"worktree-list-stub-help", []string{"worktree", "list", "--help"}},
	{"worktree-list-stub-config", []string{"worktree", "list", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"help-cmd-index", []string{"help", "index"}},
	{"help-cmd-worktree-list", []string{"help", "worktree", "list"}},
	{"backup-missing-file", []string{"backup", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"restore-missing-file", []string{"restore", "somewhere", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"run-missing-file", []string{"run", "plan", "--config", "/nonexistent-treerig-config-x7z.toml"}},
	{"run-missing-file-after-dash", []string{"run", "--config", "/nonexistent-treerig-config-x7z.toml", "plan", "--", "--config", "elsewhere"}},
}

// TestGolden replays every goldenCases entry against cli.Main and compares
// its stdout, stderr and exit code byte for byte against the committed
// fixture under testdata/golden/<name>/.
func TestGolden(t *testing.T) {
	for _, tc := range goldenCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join("testdata", "golden", tc.name)

			var stdout, stderr bytes.Buffer
			args := append([]string{"treerig"}, tc.args...)
			code := cli.Main(args, strings.NewReader(""), &stdout, &stderr, emptyGetenv)

			if *update {
				writeFixture(t, dir, stdout.String(), stderr.String(), code)
				return
			}

			wantOut := readFixtureFile(t, filepath.Join(dir, "stdout"))
			wantErr := readFixtureFile(t, filepath.Join(dir, "stderr"))
			wantCode := readFixtureCode(t, filepath.Join(dir, "exit"))

			if stdout.String() != wantOut {
				t.Errorf("stdout mismatch\n--- want ---\n%s\n--- got ---\n%s", wantOut, stdout.String())
			}
			if stderr.String() != wantErr {
				t.Errorf("stderr mismatch\n--- want ---\n%s\n--- got ---\n%s", wantErr, stderr.String())
			}
			if code != wantCode {
				t.Errorf("exit code = %d, want %d", code, wantCode)
			}
		})
	}
}

// writeFixture overwrites dir's stdout, stderr and exit files with the
// observed output of one -update run, creating dir if this is a fixture's
// first run.
func writeFixture(t *testing.T, dir, stdout, stderr string, code int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("creating %s: %v", dir, err)
	}
	writeFixtureFile(t, filepath.Join(dir, "stdout"), stdout)
	writeFixtureFile(t, filepath.Join(dir, "stderr"), stderr)
	writeFixtureFile(t, filepath.Join(dir, "exit"), strconv.Itoa(code)+"\n")
}

// writeFixtureFile writes one golden fixture file, failing the test if it
// cannot be written.
func writeFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

// emptyGetenv is a controlled, empty environment: nothing this package's
// own cases read (TREERIG_DEBUG, HOME, TREERIG_HOME) is ever set.
func emptyGetenv(string) (string, bool) { return "", false }

// readFixtureFile reads a golden fixture file, failing the test with a hint
// that it is missing if it cannot be read.
func readFixtureFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s (a committed fixture is missing? see this file's header comment): %v", path, err)
	}
	return string(data)
}

// readFixtureCode reads a golden fixture's exit-code file and parses it,
// failing the test if the contents aren't a valid integer.
func readFixtureCode(t *testing.T, path string) int {
	t.Helper()
	raw := strings.TrimSpace(readFixtureFile(t, path))
	code, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatalf("parsing %s as an exit code: %v", path, err)
	}
	return code
}
