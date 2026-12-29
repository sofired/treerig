package cli

import (
	"os"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sofired/treerig/internal/run"
	"github.com/sofired/treerig/internal/run/osrun"
	"github.com/sofired/treerig/internal/testenv"
)

// TestMain sets what MainProcess sets for the real process, since the tests
// call Main, which leaves both alone: help lists subcommands in the order
// buildProgram adds them, and commands run real subprocesses.
func TestMain(m *testing.M) {
	cobra.EnableCommandSorting = false
	newRunner = func(environ []string) run.Runner { return osrun.NewWithEnviron(environ) }
	os.Exit(testenv.Run(m))
}
