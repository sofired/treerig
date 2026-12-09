//go:build integration

package cli_test

import (
	"path/filepath"
	"testing"
)

// TestOutputFixtureDirectoriesMatchCases is TestFixtureDirectoriesMatchCases
// for testdata/output, whose case table lives in a file with the integration
// tag, so this half runs only in a build with it (CI's go job).
func TestOutputFixtureDirectoriesMatchCases(t *testing.T) {
	var names []string
	for _, tc := range outputCases() {
		names = append(names, tc.name)
	}
	for _, problem := range fixtureProblems(t, filepath.Join("testdata", "output"), names) {
		t.Error(problem)
	}
}
