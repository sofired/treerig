package registry_test

import (
	"os"
	"testing"

	"github.com/sofired/treerig/internal/testenv"
)

// TestMain strips the caller's Git, treerig, Compose and Docker variables from the test process (testenv.Run).
func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }
