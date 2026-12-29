package teardown_test

import (
	"os"
	"testing"

	"github.com/sofired/treerig/internal/testenv"
)

// TestMain runs the tests through testenv.Run, so the caller's environment cannot steer what they start.
func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }
