package overview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// goldenMaxLine is the longest line a golden file may hold: the review bot
// reads a file whole only when no line is longer, so each fixture's page is
// its own file, line for line as RenderIndexHTML writes it.
const goldenMaxLine = 1950

// TestIndexGolden checks RenderIndexHTML against the hand-maintained
// fixtures in internal/overview/testdata: index-golden.json holds each
// fixture's name and snapshot, and index-golden/<name>.html the page it
// renders. They cover: empty, placeholder, several domains and projects,
// missing and unknown worktrees, a worktree never brought up, hostile
// names, long paths needing wrap, and non-ASCII. Every byte must match.
//
// The fixtures decode straight into IndexSnapshot/IndexEntry: encoding/json
// matches a camelCase JSON key against an exported Go field case-
// insensitively when no tag says otherwise, so "repositoryId" reaches
// RepositoryID, "branch" reaches Branch (nil when the key is absent, a
// pointer to "" when it is present and empty — distinguishing "absent"
// from "empty"), and so on with no translation layer needed.
func TestIndexGolden(t *testing.T) {
	// Every fixture root is under /work/…, but pin it anyway: RenderIndexHTML
	// compacts each root against the real home directory,
	// and this test should not depend on what that happens to be wherever it
	// runs (a runner with HOME=/ would otherwise compact every root to
	// "~/work/…" and fail every fixture that carries one).
	pinHomeDir(t, "/home/treerig-test")

	data, err := os.ReadFile("testdata/index-golden.json")
	if err != nil {
		t.Fatalf("reading golden data: %v", err)
	}
	var golden struct {
		Fixtures []struct {
			Name     string        `json:"name"`
			Snapshot IndexSnapshot `json:"snapshot"`
		} `json:"fixtures"`
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatalf("parsing golden data: %v", err)
	}
	if len(golden.Fixtures) == 0 {
		t.Fatal("no golden fixtures in hand-maintained testdata/index-golden.json")
	}

	for _, fixture := range golden.Fixtures {
		t.Run(fixture.Name, func(t *testing.T) {
			path := filepath.Join("testdata", "index-golden", fixture.Name+".html")
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("reading the fixture's page: %v", err)
			}
			if got := RenderIndexHTML(fixture.Snapshot); got != string(want) {
				t.Errorf("RenderIndexHTML mismatch for %s:\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
			}
		})
	}

	// Every golden file stays readable whole, and every page has a fixture.
	pages, err := filepath.Glob(filepath.Join("testdata", "index-golden", "*.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != len(golden.Fixtures) {
		t.Errorf("%d pages under testdata/index-golden for %d fixtures; delete a page with no fixture", len(pages), len(golden.Fixtures))
	}
	for _, path := range append(pages, filepath.Join("testdata", "index-golden.json")) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if len(line) > goldenMaxLine {
				t.Errorf("%s:%d is %d bytes, over %d: the review bot cannot read it whole", path, i+1, len(line), goldenMaxLine)
			}
		}
	}
}
