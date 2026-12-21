package cli_test

// What TestV010WorktreeUpgradesToThisBuild (upgrade_v010_integration_test.go)
// shares with the default `go test ./...`: its label namespace, and the
// agreement between the test and go.yml's job for it. Whether it runs is
// oldPinGate's rule (oldpin_removal_test.go): both tests run in the same job.

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/brand"
)

// upgradeNamespace is the Docker label namespace of the worktrees
// TestV010WorktreeUpgradesToThisBuild brings up. Like oldPinNamespace it is
// fixed, so that go.yml's last step can sweep what a killed run left behind,
// and nothing else carries it.
const upgradeNamespace = "dev.treerig-test-upgrade"

// TestUpgradeWorkflowAgreesWithTheTest keeps go.yml's job for the upgrade
// test, which lists its name and sweeps its label namespace, and the Go code
// that defines both, in step. It skips where the workflow is not (a source
// archive).
func TestUpgradeWorkflowAgreesWithTheTest(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/go.yml")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no .github/workflows/go.yml in this tree")
	}
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	for what, literal := range map[string]string{
		"the test":                        "TestV010WorktreeUpgradesToThisBuild",
		"the sweep of each test's router": "$root/$name/treerig-home",
		"the test's managed label":        brand.ManagedLabel(upgradeNamespace),
	} {
		if !strings.Contains(workflow, literal) {
			t.Errorf(".github/workflows/go.yml never names %s, %s, which the test defines", literal, what)
		}
	}
}
