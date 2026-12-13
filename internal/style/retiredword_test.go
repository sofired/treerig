package style

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// retiredWord is the word 1.0 retires (docs/design/cli-1.0.md, "Words"),
// joined at run time so this file never spells it and needs no allow-list
// entry of its own.
const retiredWord = "check" + "out"

// retiredWordAllowed are the places the word stays for good, each with why.
// Git's own words never need an entry: retiredWordCheck skips them. #218's
// final list also expects the release notes, CHANGELOG.md and
// docs/upgrading-to-1.0.md, which quote the old check IDs; the pull request
// that first quotes one there adds its entry, since an entry that matches
// nothing fails the check.
var retiredWordAllowed = []allowedPath{
	{prefix: "docs/design/", why: "design notes record what was decided"},
	{prefix: "internal/commands/testdata/oldpin/", why: "recordings of what the released 0.1.x binaries printed"},
}

// retiredWordUnswept are the files #218's steps 2 to 4 have not swept yet,
// keyed by the step that sweeps them. Each step deletes its list; the check
// reports an entry whose file no longer has the word, and a new file with the
// word fails, whichever package it is in.
var retiredWordUnswept = map[string][]string{
	"#218 step 2": {
		"internal/commands/commandstest/compose.go",
		"internal/commands/commandstest/world.go",
		"internal/commands/context.go",
		"internal/commands/context_test.go",
		"internal/commands/dev_docker_integration_test.go",
		"internal/commands/doctor_format_internal_test.go",
		"internal/commands/doctor.go",
		"internal/commands/doctor_hostroutes.go",
		"internal/commands/doctor_hostroutes_internal_test.go",
		"internal/commands/doctor_internal_test.go",
		"internal/commands/doctor_ports.go",
		"internal/commands/doctor_ports_internal_test.go",
		"internal/commands/doctor_router.go",
		"internal/commands/doctor_router_test.go",
		"internal/commands/doctor_shared.go",
		"internal/commands/doctor_test.go",
		"internal/commands/env.go",
		"internal/commands/export_test.go",
		"internal/commands/host_routes_docker_integration_test.go",
		"internal/commands/init.go",
		"internal/commands/init_test.go",
		"internal/commands/mutate.go",
		"internal/commands/nested_lock_test.go",
		"internal/commands/relocate.go",
		"internal/commands/relocate_internal_test.go",
		"internal/commands/remove_interrupt_internal_test.go",
		"internal/commands/remove_interrupt_test.go",
		"internal/commands/rename.go",
		"internal/commands/rename_test.go",
		"internal/commands/route.go",
		"internal/commands/router.go",
		"internal/commands/router_test.go",
		"internal/commands/shared_cmd_test.go",
		"internal/commands/shared_docker_integration_test.go",
		"internal/commands/shared.go",
		"internal/commands/shared_race_integration_test.go",
		"internal/commands/shared_review_test.go",
		"internal/commands/shared_routes_docker_integration_test.go",
		"internal/commands/shared_routes_gone_docker_integration_test.go",
		"internal/commands/shared_routes_test.go",
		"internal/commands/shared_state.go",
		"internal/commands/shared_test.go",
		"internal/commands/teardown_gate.go",
		"internal/commands/teardown_gate_test.go",
		"internal/commands/teardown.go",
		"internal/commands/teardown_release.go",
		"internal/commands/teardown_release_test.go",
		"internal/commands/unlock.go",
		"internal/commands/unlock_test.go",
		"internal/commands/up_docker_integration_test.go",
		"internal/commands/up.go",
		"internal/commands/up_integration_test.go",
		"internal/commands/up_ports_docker_integration_test.go",
		"internal/commands/up_test.go",
	},
	"#218 step 3": {
		"internal/backend/compose_up_integration_test.go",
		"internal/binstore/binstore.go",
		"internal/cli/backup_integration_test.go",
		"internal/cli/completion.go",
		"internal/cli/completion_golden_test.go",
		"internal/cli/dev_integration_test.go",
		"internal/cli/json_wiring_test.go",
		"internal/cli/output_integration_test.go",
		"internal/cli/passwdhome.go",
		"internal/cli/program.go",
		"internal/cli/relocate_integration_test.go",
		"internal/cli/rename_integration_test.go",
		"internal/cli/run_integration_test.go",
		"internal/cli/signal_integration_test.go",
		"internal/cli/streams_integration_test.go",
		"internal/cli/teardown_gate_integration_test.go",
		"internal/cli/testdata/golden/bare-root/stderr",
		"internal/cli/testdata/golden/complete-root/stdout",
		"internal/cli/testdata/golden/help-all/stdout",
		"internal/cli/testdata/golden/help-cmd-a-b/stderr",
		"internal/cli/testdata/golden/help-cmd-nonexistent/stderr",
		"internal/cli/testdata/golden/help-cmd-shared-down/stdout",
		"internal/cli/testdata/golden/help-doctor/stdout",
		"internal/cli/testdata/golden/help-root-command/stdout",
		"internal/cli/testdata/golden/help-root-long/stdout",
		"internal/cli/testdata/golden/help-root-short/stdout",
		"internal/cli/testdata/golden/help-shared-down/stdout",
		"internal/cli/testdata/golden/progress-auto/stderr",
		"internal/cli/testdata/golden/progress-plain/stderr",
		"internal/cli/testdata/golden/verbose-long/stderr",
		"internal/cli/testdata/golden/verbose-short/stderr",
		"internal/cli/testdata/output/doctor --json/stdout",
		"internal/cli/testdata/output/doctor with hooks configured/stdout",
		"internal/cli/testdata/output/doctor with no " + retiredWord + "/docker",
		"internal/cli/testdata/output/doctor with no " + retiredWord + "/exit",
		"internal/cli/testdata/output/doctor with no " + retiredWord + "/stderr",
		"internal/cli/testdata/output/doctor with no " + retiredWord + "/stdout",
		"internal/cli/testdata/output/down/indexpage",
		"internal/cli/testdata/output/list --all --refresh, Docker not answering/indexpage",
		"internal/cli/testdata/output/list --all --refresh, Docker not answering/stdout",
		"internal/cli/testdata/output/list --all --refresh/indexpage",
		"internal/cli/testdata/output/list --all --refresh --json/indexpage",
		"internal/cli/testdata/output/list --all --refresh --json/stdout",
		"internal/cli/testdata/output/list --all --refresh/stdout",
		"internal/cli/testdata/output/list --all/stdout",
		"internal/cli/testdata/output/list, an interrupted removal/stdout",
		"internal/cli/testdata/output/list, a running service's URL/stdout",
		"internal/cli/testdata/output/list, Docker not answering/stdout",
		"internal/cli/testdata/output/list --json, a running service's URL/stdout",
		"internal/cli/testdata/output/list --json/stdout",
		"internal/cli/testdata/output/list, router stopped/stdout",
		"internal/cli/testdata/output/list/stdout",
		"internal/cli/testdata/output/status, an identity marker with no format line/stderr",
		"internal/cli/testdata/output/status/docker",
		"internal/cli/testdata/output/status, Docker not answering/docker",
		"internal/cli/testdata/output/status --json/docker",
		"internal/cli/testdata/output/status --json, router stopped/docker",
		"internal/cli/testdata/output/status of a named worktree, outside a repository/docker",
		"internal/cli/testdata/output/status, router on another port/docker",
		"internal/cli/testdata/output/status, router stopped/docker",
		"internal/cli/up_integration_test.go",
		"internal/config/config_test.go",
		"internal/config/schema.go",
		"internal/config/start.go",
		"internal/layout/layout.go",
		"internal/lock/scope.go",
		"internal/registry/format_test.go",
		"internal/registry/identity.go",
		"internal/registry/registry.go",
		"internal/registry/registry_integration_test.go",
		"internal/registry/registry_test.go",
		"internal/registry/registrytest/scratch.go",
		"internal/registry/rename_test.go",
		"internal/releasefetch/cosign.go",
		"internal/releasefetch/cosign_test.go",
		"internal/shared/definition.go",
		"internal/shared/definition_integration_test.go",
		"internal/shared/definition_internal_test.go",
		"internal/shared/shared.go",
		"internal/shared/shared_test.go",
		"internal/stateformat/stateformat.go",
		"internal/teardown/trust.go",
		"internal/teardown/trust_test.go",
		"internal/text/text.go",
	},
	"#218 step 4": {
		"AGENTS.md",
		"CONTRIBUTING.md",
		"docs/compose.md",
		"docs/doctor.md",
		"docs/hooks.md",
		"docs/output-and-exit-codes.md",
		"docs/platforms.md",
		"docs/settings.md",
		"docs/shared-services.md",
		"docs/teardown-pin.md",
		"docs/troubleshooting.md",
		"docs/trust-model.md",
		"docs/upgrading-from-a-pre-rename-build.md",
		"docs/worktrees.md",
		".github/scripts/release-smoke.sh",
		".gitignore",
		"README.md",
		"SECURITY.md",
		".taplo.toml",
	},
}

// ruleFiles state the rule, so they may name the word set off as a word.
var ruleFiles = []string{"AGENTS.md", "CONTRIBUTING.md", ".github/pr-review-bot.md"}

// retiredWordCheck builds the nameCheck for the word in any letter case,
// inside identifiers too (a "newWorktreeFixture" replaces its "new…Fixture"),
// in a file's content or its path. It skips Git's own words, which stay: the
// word after "git" (in any case, after Git's options, across spaces or a
// line break), "git-<word>", "actions/<word>" and "sparse <word>" or
// "sparse-<word>". In ruleFiles only, it also skips the word set off as a
// word, quoted or in italics, which is how they state the rule.
func retiredWordCheck(allowed []allowedPath, unswept map[string][]string) nameCheck {
	check := nameCheck{
		allowed:   append([]allowedPath(nil), allowed...),
		allowName: "retiredWordAllowed in internal/style/retiredword_test.go (retiredWordUnswept is #218's list, not for new files)",
		staleName: "retiredWordAllowed or retiredWordUnswept",
	}
	for step, paths := range unswept {
		for _, p := range paths {
			check.allowed = append(check.allowed, allowedPath{prefix: p, why: step + " sweeps it", exact: true})
		}
	}
	// An option and its value end at a quote or a code delimiter, so text
	// after a closed span ("`git --version`.") is never read as Git's.
	gitOwn := regexp.MustCompile("(?i)(?:\\bgit(?:\\s+-[^\\s`'\"]+(?:\\s+[^-\\s`'\"][^\\s`'\"]*)?)*\\s+|\\bgit-|\\bactions/|\\bsparse[\\s-]+)$")
	quoted := regexp.MustCompile(`^(?:"[^"]*"|\*[^*]*\*)$`)
	check.rules = []nameRule{{
		pattern: regexp.MustCompile(`(?i)` + retiredWord),
		name:    retiredWord,
		instead: "worktree, directory or environment",
		skip: func(path, text string, loc []int) bool {
			// A window, not the whole prefix: matching to the file's start on
			// every hit is quadratic, and Git's words sit just before the word.
			if gitOwn.MatchString(text[max(0, loc[0]-200):loc[0]]) {
				return true
			}
			if !slices.Contains(ruleFiles, path) || loc[0] == 0 || loc[1] == len(text) {
				return false
			}
			return quoted.MatchString(text[loc[0]-1 : loc[1]+1])
		},
	}}
	return check
}

// No tracked file outside the allow-lists uses the retired word, in its
// content or its path, and every allow-list entry is still needed.
func TestRetiredWord(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	check := retiredWordCheck(retiredWordAllowed, retiredWordUnswept)
	if problems := check.problems(trackedText(t, root)); len(problems) > 0 {
		t.Fatalf("retired-word check failed (rule and allow-lists: internal/style/retiredword_test.go; "+
			"policy: CONTRIBUTING.md, \"One set of words\"):\n  %s", strings.Join(problems, "\n  "))
	}
}

// TestRetiredWordDetector proves the check finds the word in any case,
// inside an identifier, at either end of a file and in a path; skips Git's
// own words in content and in paths, and the word quoted or in italics in
// the rule's own files only; leaves allowed and unswept files alone, but
// not a file named after an unswept one; and
// reports a stale entry.
func TestRetiredWordDetector(t *testing.T) {
	w, title := retiredWord, "Check"+"out"
	check := retiredWordCheck(
		[]allowedPath{{prefix: "docs/design/", why: "design"}},
		map[string][]string{"#218 step 2": {"internal/a.go", "internal/gone.go"}},
	)
	files := map[string]string{
		"README.md":                    "Clone the " + w + ".\n",
		"docs/quoted.md":               "Not the \"" + w + "\" page.\n",
		"AGENTS.md":                    "No new \"" + w + "\". *" + title + "* goes. **" + w + "**.\n",
		"docs/git.md":                  "Use `git " + w + "`, `actions/" + w + "@v7`, Git " + w + ", `git -C dir " + w + "`,\n`git\n" + w + "` and git-" + w + ".\n",
		"docs/after-span.md":           "Run `git --version`.\n" + title + " the directory.\n",
		"internal/x.go":                "f := new" + title + "Fixture()\nx := \"" + w + "\"\n",
		"internal/ends.go":             w,
		"scripts/s.sh":                 "git " + w + " -q -b main\n# a sparse " + w + ", a sparse-" + w + "\n",
		"testdata/no " + w + "/x":      "",
		"docs/git-sparse-" + w + ".md": "",
		"docs/design/cli.md":           "The " + w + " goes.\n",
		"internal/a.go":                "// a " + w + "\n",
		"internal/a.go.orig":           "// a " + w + "\n",
		"internal/gone.go":             "// swept\n",
	}
	keep := `; write "worktree, directory or environment" instead, or, if this place must keep it, add it to ` +
		`retiredWordAllowed in internal/style/retiredword_test.go (retiredWordUnswept is #218's list, not for new files)`
	want := []string{
		"README.md:1: \"" + w + "\"" + keep,
		"docs/after-span.md:2: \"" + w + "\"" + keep,
		"docs/quoted.md:1: \"" + w + "\"" + keep,
		"internal/a.go.orig:1: \"" + w + "\"" + keep,
		"internal/ends.go:1: \"" + w + "\"" + keep,
		"internal/x.go:1: \"" + w + "\"" + keep,
		"internal/x.go:2: \"" + w + "\"" + keep,
		`retiredWordAllowed or retiredWordUnswept: "internal/gone.go" (#218 step 2 sweeps it) no longer matches anything: delete the entry`,
		"testdata/no " + w + "/x (its path): \"" + w + "\"" + keep,
	}
	got := check.problems(files)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("problems:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
