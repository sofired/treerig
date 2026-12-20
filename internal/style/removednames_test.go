package style

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

// removedName is a command 1.0 removed, as a user types it after the
// program's name, and what to type instead. A pull request that removes a
// command adds it here, rewrites each place that tells a reader to run it,
// and lists in removedNameAllowed each place that must keep it
// (CONTRIBUTING.md, "User-visible changes").
//
// The check sees a name after "treerig", "trig" or a Go message's "%s" for
// the program's name. It does not see one run as bare arguments, such as
// release-smoke.sh's "$binary" worktree remove, which talks to old releases,
// and it holds no removed flags: a removed flag is held by the upgrade page and
// the tests of the command it belonged to. Global flags before the command
// (-v, --progress, --config) are matched.
type removedName struct {
	typed   string
	instead string
}

// removedNames are the commands 1.0 removed so far.
var removedNames = []removedName{
	{typed: "urls", instead: "status"},
	{typed: "index", instead: "list --all"},
	{typed: "worktree list", instead: "list"},
	{typed: "worktree remove", instead: "remove"},
}

// removedNameAllowed are the only places a removed name may stay, each with
// why. #219, which removes the stubs, deletes the entries that name them; a
// removal split across pull requests lists the places it has not swept yet,
// naming the pull request that will.
var removedNameAllowed = []allowedPath{
	{prefix: "docs/design/", why: "design notes record what was decided"},
	{prefix: "docs/upgrading-to-1.0.md", why: "the upgrade page says what to run instead"},
	{prefix: "docs/json-output.md", why: "describes the stubs, until #219 removes them"},
	{prefix: "docs/output-and-exit-codes.md", why: "describes the stubs, until #219 removes them"},
	{prefix: "docs/overview.md", why: "describes the index stub, until #219 removes it"},
	{prefix: "internal/cli/json_wiring_test.go", why: "tests the stubs, until #219"},
	{prefix: "internal/cli/testdata/golden/urls-stub", why: "the urls stub's goldens, until #219"},
	{prefix: "internal/cli/testdata/golden/index-stub", why: "the index stub's goldens, until #219"},
	{prefix: "internal/cli/testdata/golden/help-cmd-index/", why: "the index stub's help golden, until #219"},
	{prefix: "internal/cli/testdata/golden/worktree-list-stub", why: "the worktree list stub's goldens, until #219"},
	{prefix: "internal/cli/testdata/golden/help-cmd-worktree-list/", why: "the worktree list stub's help golden, until #219"},
	{prefix: "internal/cli/testdata/output/urls/", why: "the urls stub's output, until #219"},
	{prefix: "internal/cli/testdata/output/urls --json/", why: "the urls stub's output, until #219"},
	{prefix: "internal/cli/testdata/output/index, a stub/", why: "the index stub's output, until #219"},
	{prefix: "internal/cli/testdata/output/index --json, a stub/", why: "the index stub's output, until #219"},
	{prefix: "internal/cli/testdata/output/worktree list, a stub/", why: "the worktree list stub's output, until #219"},
	{prefix: "internal/cli/testdata/output/worktree list --json, a stub/", why: "the worktree list stub's output, until #219"},
	{prefix: "internal/cli/testdata/golden/worktree-remove-stub", why: "the worktree remove stub's goldens, until #219"},
	{prefix: "internal/cli/testdata/golden/help-cmd-worktree-remove/", why: "the worktree remove stub's help golden, until #219"},
	{prefix: "README.md", why: "describes 0.1.0 until 1.0.0-rc.1 (owner, 2026-12-14)"},
	{prefix: "internal/commands/teardown_oldpin_fixture_test.go", why: "the command a 0.1.x pin is run with is its own, not this build's"},
	{prefix: "internal/commands/teardown_probe_test.go", why: "the argv a 0.1.x pin is run with is its own command"},
	{prefix: "internal/commands/testdata/oldpin/", why: "recorded answers of the 0.1.x releases, which have no top-level remove"},
}

// allowedPath is a file, or with a trailing slash every file under a
// directory, that a nameCheck lets name what its rules forbid, and why. A
// path that is not a directory also matches as a prefix of a file name, so
// one entry covers a family of golden directories ("urls-stub",
// "urls-stub-json").
//
// exact, when set, makes the entry match its own path only, for a list that
// names single files and must not cover a file named after one
// ("env.go.orig").
type allowedPath struct {
	prefix string
	why    string
	exact  bool
}

// nameRule is one thing a nameCheck forbids: the pattern that finds it, in
// a file's content or its path, the name a failure message gives it, and
// what to write instead. skip, when set, excuses a hit the pattern cannot
// tell apart by itself, such as Git's own words for the retired-word check;
// it gets the hit's file path, the file's text and the hit's location.
type nameRule struct {
	pattern *regexp.Regexp
	name    string
	instead string
	skip    func(path, text string, loc []int) bool
}

// nameCheck is a table of rules and the paths allowed to break them, which
// table is the Go variable a failure message tells a contributor to edit.
// The removed-names check is one; the retired-word check
// (retiredword_test.go) is another.
// allowName is what a hit's message tells a contributor to add the place to;
// staleName, when set, names the lists a stale entry can be in instead.
type nameCheck struct {
	rules     []nameRule
	allowed   []allowedPath
	allowName string
	staleName string
}

// The pieces of a removed name's pattern.
const (
	// programName is the program as a user types it, or the "%s" a Go
	// message fills with it, quoted as messages quote commands ('%s status').
	programName = `(?:\b(?:treerig|trig)|['"\x60]%s)`
	// wordGap joins two words across spaces, or across a line break that a
	// Markdown blockquote, a Go comment or a shell comment continues.
	wordGap = `(?:[ \t]+|[ \t]*\r?\n[ \t]*(?:(?:>|//|#)[ \t]*)?)`
	// globalFlag is a flag every command takes, which a user may write
	// between the program's name and the command: -v, --verbose, and
	// --progress or --config with their value.
	globalFlag = `(?:-v|--verbose|--(?:progress|config)(?:=|[ \t]+)[^\s\x60'"]+)`
	// nameEnd ends a name: anything but a word character, a dot or a
	// hyphen; a dot that ends a sentence or a code span; or the end of the
	// text. So "index.html" and "index-page" are other words.
	nameEnd = `(?:[^\w.-]|\.(?:\W|$)|$)`
)

// removedNamesCheck builds the nameCheck for names: each one after the
// program's name, its words matched across a wrapped line.
func removedNamesCheck(names []removedName, allowed []allowedPath) nameCheck {
	check := nameCheck{allowed: allowed, allowName: "removedNameAllowed"}
	for _, n := range names {
		words := strings.Fields(n.typed)
		for i, w := range words {
			words[i] = regexp.QuoteMeta(w)
		}
		check.rules = append(check.rules, nameRule{
			pattern: regexp.MustCompile(programName + `(?:` + wordGap + globalFlag + `)*` + wordGap + strings.Join(words, wordGap) + nameEnd),
			name:    "treerig " + n.typed,
			instead: "treerig " + n.instead,
		})
	}
	return check
}

// problems returns, sorted, each hit of a rule in files, in a file's path or
// its content, outside the allowed paths, and each allowed path that no rule
// hits, which is stale. files maps a slash-separated path to its content.
func (c nameCheck) problems(files map[string]string) []string {
	var out []string
	used := make([]bool, len(c.allowed))
	for path, text := range files {
		var allowedBy []int
		for i, a := range c.allowed {
			if path == a.prefix || !a.exact && strings.HasPrefix(path, a.prefix) {
				allowedBy = append(allowedBy, i)
			}
		}
		report := func(where string, rule nameRule) {
			if len(allowedBy) > 0 {
				for _, i := range allowedBy {
					used[i] = true
				}
				return
			}
			out = append(out, fmt.Sprintf("%s: %q; write %q instead, or, if this place must keep it, add it to %s",
				where, rule.name, rule.instead, c.allowName))
		}
		for _, rule := range c.rules {
			for _, loc := range rule.pattern.FindAllStringIndex(path, -1) {
				if rule.skip == nil || !rule.skip(path, path, loc) {
					report(path+" (its path)", rule)
					break
				}
			}
			for _, loc := range rule.pattern.FindAllStringIndex(text, -1) {
				if rule.skip != nil && rule.skip(path, text, loc) {
					continue
				}
				report(fmt.Sprintf("%s:%d", path, strings.Count(text[:loc[0]], "\n")+1), rule)
			}
		}
	}
	stale := c.staleName
	if stale == "" {
		stale = c.allowName
	}
	for i, a := range c.allowed {
		if !used[i] {
			out = append(out, fmt.Sprintf("%s: %q (%s) no longer matches anything: delete the entry", stale, a.prefix, a.why))
		}
	}
	sort.Strings(out)
	return out
}

// trackedCache holds trackedText's result per root, so the repository's
// files are read once per test binary, not once per check.
var trackedCache struct {
	sync.Mutex
	files map[string]map[string]string
}

// trackedText reads every tracked file under root that the working tree
// has. A file that is not text (it has a NUL byte) and anything that is not a
// regular file, such as a symbolic link, is kept with no content, so a rule
// still sees its path. One git still lists but the working tree no longer has
// (deleted but not yet staged, or outside a sparse-checkout cone) is skipped, as
// the other repository tests do. The result is read once per root and
// shared by every check, which must not change it.
func trackedText(t *testing.T, root string) map[string]string {
	t.Helper()
	trackedCache.Lock()
	defer trackedCache.Unlock()
	if files, ok := trackedCache.files[root]; ok {
		return files
	}
	files := map[string]string{}
	for _, name := range trackedFiles(t, root) {
		path := filepath.Join(root, filepath.FromSlash(name))
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		files[name] = ""
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		if !bytes.Contains(data, []byte{0}) {
			files[name] = string(data)
		}
	}
	if trackedCache.files == nil {
		trackedCache.files = map[string]map[string]string{}
	}
	trackedCache.files[root] = files
	return files
}

// No doc, message or test outside the allow-list tells a reader to run a
// command 1.0 removed, and every allow-list entry is still needed.
func TestRemovedNames(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	check := removedNamesCheck(removedNames, removedNameAllowed)
	if problems := check.problems(trackedText(t, root)); len(problems) > 0 {
		t.Fatalf("removed-name check failed (rules and allow-list: internal/style/removednames_test.go; "+
			"policy: CONTRIBUTING.md, \"User-visible changes\"):\n  %s", strings.Join(problems, "\n  "))
	}
}

// Each removed name is in the upgrade page, as a code span, so someone who
// ran it can find what to run instead.
func TestRemovedNamesInUpgradeNotes(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "docs", "upgrading-to-1.0.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range removedNames {
		span := regexp.MustCompile("`(?:treerig|trig) " + regexp.QuoteMeta(n.typed) + "(?: [^`]*)?`")
		if !span.Match(data) {
			t.Errorf("docs/upgrading-to-1.0.md has no code span for %q: add its row to \"If you ran X, run Y\"", "treerig "+n.typed)
		}
	}
}

// TestNameCheckDetector proves the check finds what it looks for: across a
// wrapped line (plain, in a blockquote, a Go comment or a shell comment),
// under either program name, after global flags and in a Go message's "%s", in a path as well as
// in content. It also proves the check leaves allowed paths, longer words and
// skipped hits alone, and reports a stale allow-list entry. The program's
// name is joined on at run time, so this file never spells a removed name.
func TestNameCheckDetector(t *testing.T) {
	const program, alias = "tree" + "rig", "t" + "rig"
	check := removedNamesCheck(
		[]removedName{{typed: "worktree list", instead: "list"}, {typed: "urls", instead: "status"}},
		[]allowedPath{{prefix: "docs/design/", why: "design"}, {prefix: "golden/urls-stub", why: "stub"}, {prefix: "unused.md", why: "nothing here"}},
	)
	// A rule that skips one hit, as the retired-word check skips Git's own words.
	check.rules[1].skip = func(_, text string, loc []int) bool {
		return strings.HasSuffix(text[:loc[0]], "keep ")
	}
	files := map[string]string{
		"README.md":                         "Run `" + program + " worktree list` to see them.\n",
		"docs/guide.md":                     "First this.\nThen run `" + alias + "\n  worktree list --all`.\n",
		"docs/quote.md":                     "> Run " + program + "\n> worktree list.\n",
		"internal/x/msg.go":                 "// Run\n\tf(\"run '%" + "s urls' instead\")\n",
		"internal/x/comment.go":             "// try " + program + "\n// urls first\n",
		"scripts/run.sh":                    "# then " + program + "\n#   worktree list\n",
		"docs/" + program + " urls/page.md": "a page under a directory named after the removed command\n",
		"docs/other.md":                     "The " + program + " urlsx tool, " + program + " worktree lister, " + program + " urls.html and " + program + " urls-page are other words.\n",
		"docs/skipped.md":                   "We keep " + program + " urls here.\n",
		"docs/flags.md":                     "Run " + program + " -v --config x.toml worktree list.\n",
		"docs/span.md":                      "Run `" + program + " urls.` or (" + alias + " urls.)\n",
		"internal/x/read.go":                "f(\"could not read %" + "s urls: %v\", name, err)\n",
		"docs/design/cli.md":                "`" + program + " urls` was removed.\n",
		"golden/urls-stub-json/err":         "'" + program + " urls' is now '" + program + " status'.\n",
	}
	urls, list := `"`+program+` urls"; write "`+program+` status" instead`, `"`+program+` worktree list"; write "`+program+` list" instead`
	keep := ", or, if this place must keep it, add it to removedNameAllowed"
	want := []string{
		"README.md:1: " + list + keep,
		"docs/flags.md:1: " + list + keep,
		"docs/guide.md:2: " + list + keep,
		"docs/quote.md:1: " + list + keep,
		"docs/span.md:1: " + urls + keep,
		"docs/span.md:1: " + urls + keep,
		"docs/" + program + " urls/page.md (its path): " + urls + keep,
		"internal/x/comment.go:1: " + urls + keep,
		"internal/x/msg.go:2: " + urls + keep,
		`removedNameAllowed: "unused.md" (nothing here) no longer matches anything: delete the entry`,
		"scripts/run.sh:1: " + list + keep,
	}
	got := check.problems(files)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("problems:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
