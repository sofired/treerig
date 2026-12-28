package cli_test

// What TestRealV010PinRemovesARealWorktree
// (oldpin_removal_integration_test.go) decides without a Docker daemon:
// whether it runs, which is a plain function over the environment and so is
// tested here, in the default `go test ./...`, as is the agreement between the
// test and go.yml's job for it.

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/sofired/treerig/internal/backend"
	"github.com/sofired/treerig/internal/brand"
	"github.com/sofired/treerig/internal/router"
)

const (
	// oldPinRequiredEnv is set to 1 by go.yml's job for this test, and by
	// nothing else. Without it the test skips, so the other jobs that run
	// internal/cli leave it to that job.
	oldPinRequiredEnv = "TREERIG_TEST_V010_REQUIRED"
	// oldPinBinaryEnv names the v0.1.0 binary that
	// `release-smoke.sh fetch-old` extracted and checked.
	oldPinBinaryEnv = "TREERIG_TEST_V010_BINARY"
	// oldPinRootEnv names the scratch directory the job gives the tests: each
	// keeps its treerig root in a directory named for it under this one
	// (<root>/<test name>/treerig-home), so that go.yml's last step knows where
	// to look. Without it a test makes its own temporary directory.
	oldPinRootEnv = "TREERIG_TEST_V010_ROOT"
	// oldPinNamespace is the Docker label namespace of the worktree the test
	// brings up. It is fixed, not random, so that go.yml's last step can sweep
	// what a killed run left behind without knowing the run. It is the
	// ownership boundary of the test's own resources: nothing else carries it,
	// so sweeping it can touch nothing of anyone's.
	oldPinNamespace = "dev.treerig-test-oldpin"
)

// oldPinGateResult is what oldPinGate decided: a reason to skip, a reason to
// fail, or (both empty) to run with binary.
type oldPinGateResult struct {
	binary, skip, fail string
}

// oldPinGate decides whether TestRealV010PinRemovesARealWorktree runs, from
// the environment getenv reads.
//
// The test starts the shared router, which is one Compose project per Docker
// daemon, so it must never run beside a developer's own router; and the
// docker job's shards and the go jobs run internal/cli under Actions too,
// where they must leave it alone. So the rule has two gates and then a
// requirement:
//
//   - not under GitHub Actions (GITHUB_ACTIONS is not "true"): skip, whatever
//     else is set;
//   - under Actions without TREERIG_TEST_V010_REQUIRED=1: skip, because this
//     is not the job that exists for it;
//   - with both: the test is required, so a missing v0.1.0 binary is a
//     failure, never a skip, and so is a missing Docker (the test checks it).
//
// A flag that only the job sets is what lets "Actions" mean both "skip" (the
// shards) and "fail" (its own job) without the test knowing which job it is in.
func oldPinGate(getenv func(string) string) oldPinGateResult {
	if getenv("GITHUB_ACTIONS") != "true" {
		return oldPinGateResult{skip: "this test runs only under GitHub Actions: it starts the shared router, the Docker daemon's one fixed project, which must not meet a developer's own"}
	}
	if getenv(oldPinRequiredEnv) != "1" {
		return oldPinGateResult{skip: oldPinRequiredEnv + "=1 is not set; only the docker-old-pin job in .github/workflows/go.yml sets it, so this test is skipped elsewhere"}
	}
	binary := getenv(oldPinBinaryEnv)
	if binary == "" {
		return oldPinGateResult{fail: oldPinRequiredEnv + "=1 is set but " + oldPinBinaryEnv + " is not; set it to the binary `.github/scripts/release-smoke.sh fetch-old --dir DIR` extracts (DIR/bin/treerig)"}
	}
	return oldPinGateResult{binary: binary}
}

func TestOldPinGate(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}

	t.Run("outside GitHub Actions it skips, even when the job's variables are set", func(t *testing.T) {
		got := oldPinGate(env(map[string]string{oldPinRequiredEnv: "1", oldPinBinaryEnv: "/v010"}))
		if got.skip == "" || got.fail != "" || got.binary != "" {
			t.Fatalf("gate = %+v, want a skip", got)
		}
	})

	t.Run("under Actions without the job's flag it skips: the shards that run the package leave it alone", func(t *testing.T) {
		got := oldPinGate(env(map[string]string{"GITHUB_ACTIONS": "true"}))
		if got.skip == "" || got.fail != "" || got.binary != "" {
			t.Fatalf("gate = %+v, want a skip", got)
		}
		if !strings.Contains(got.skip, oldPinRequiredEnv) {
			t.Errorf("skip = %q, want it to name %s", got.skip, oldPinRequiredEnv)
		}
	})

	t.Run("under Actions with the flag and no v0.1.0 binary it fails, never skips", func(t *testing.T) {
		got := oldPinGate(env(map[string]string{"GITHUB_ACTIONS": "true", oldPinRequiredEnv: "1"}))
		if got.fail == "" || got.skip != "" || got.binary != "" {
			t.Fatalf("gate = %+v, want a failure", got)
		}
		if !strings.Contains(got.fail, oldPinBinaryEnv) {
			t.Errorf("fail = %q, want it to name %s", got.fail, oldPinBinaryEnv)
		}
	})

	t.Run("under Actions with the flag and the binary it runs", func(t *testing.T) {
		got := oldPinGate(env(map[string]string{"GITHUB_ACTIONS": "true", oldPinRequiredEnv: "1", oldPinBinaryEnv: "/v010"}))
		if got != (oldPinGateResult{binary: "/v010"}) {
			t.Fatalf("gate = %+v, want to run with /v010", got)
		}
	})

	t.Run("any flag value but 1 is not the flag", func(t *testing.T) {
		got := oldPinGate(env(map[string]string{"GITHUB_ACTIONS": "true", oldPinRequiredEnv: "true", oldPinBinaryEnv: "/v010"}))
		if got.skip == "" {
			t.Fatalf("gate = %+v, want a skip", got)
		}
	})
}

// TestOldPinWorkflowAgreesWithTheTest keeps go.yml's job for this test, which
// sets its variables and sweeps what a killed run left, and the Go code that
// defines the same names, labels and test name, in step. It skips where the
// workflow is not (a source archive).
func TestOldPinWorkflowAgreesWithTheTest(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/go.yml")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no .github/workflows/go.yml in this tree")
	}
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	for what, literal := range map[string]string{
		"the required flag":         oldPinRequiredEnv,
		"the binary variable":       oldPinBinaryEnv,
		"the root variable":         oldPinRootEnv,
		"the test's managed label":  brand.ManagedLabel(oldPinNamespace),
		"the router's home label":   router.RouterHomeLabel,
		"the Compose project label": backend.ComposeProjectLabel,
		"the test":                  "TestRealV010PinRemovesARealWorktree",
	} {
		if !strings.Contains(workflow, literal) {
			t.Errorf(".github/workflows/go.yml never names %s, %s, which the test defines", literal, what)
		}
	}
}
