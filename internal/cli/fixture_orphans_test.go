package cli_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestFixtureDirectoriesMatchCases fails on a golden or teardown fixture
// directory no case names, and on a case with no directory (#279). -update
// creates fixtures and never prunes them, so a case that is renamed or
// deleted leaves its old directory behind, unread and still passing. The
// output tree is checked by TestOutputFixtureDirectoriesMatchCases, which
// needs the integration tag; other entries of testdata are not case
// directories and are not inspected.
func TestFixtureDirectoriesMatchCases(t *testing.T) {
	var golden []string
	for _, tc := range goldenCases {
		golden = append(golden, tc.name)
	}
	for _, tc := range completionGoldenCases(completionFixture{}) {
		golden = append(golden, tc.name)
	}
	for _, tree := range []struct {
		name  string
		cases []string
	}{
		{"golden", golden},
		{"teardown", teardownFixtureNames()},
	} {
		t.Run(tree.name, func(t *testing.T) {
			for _, problem := range fixtureProblems(t, filepath.Join("testdata", tree.name), tree.cases) {
				t.Error(problem)
			}
		})
	}
}

// fixtureProblems compares the case names of one tree with the entries of
// its directory root and returns a message for each mismatch: a name given
// by two cases, a case with no directory, and an entry (a directory, or a
// stray file or symlink) that no case names.
func fixtureProblems(t *testing.T, root string, names []string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	onDisk := make(map[string]bool, len(entries))
	for _, e := range entries {
		onDisk[e.Name()] = e.IsDir()
	}

	var problems []string
	named := make(map[string]bool, len(names))
	for _, name := range names {
		if named[name] {
			problems = append(problems, fmt.Sprintf("two cases are named %q: rename one, since each case has its own directory under %s", name, root))
		}
		named[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		if isDir, ok := onDisk[name]; !ok || !isDir {
			problems = append(problems, fmt.Sprintf("case %q has no directory %s: restore or recreate the directory, or delete the case", name, filepath.Join(root, name)))
		}
	}
	for _, e := range entries {
		if !named[e.Name()] {
			kind := "directory"
			if !e.IsDir() {
				kind = "entry"
			}
			problems = append(problems, fmt.Sprintf("%s is used by no case (-update never prunes): delete the %s, git mv it to its case's new name, or add the case", filepath.Join(root, e.Name()), kind))
		}
	}
	return problems
}
