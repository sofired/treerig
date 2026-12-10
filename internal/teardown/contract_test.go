package teardown_test

import (
	"testing"

	"github.com/sofired/treerig/internal/teardown"
)

// The answer to the probe is contract 1's line, exactly: a change to it is a
// new contract number, never an edit of this one.
func TestContractLine(t *testing.T) {
	if got, want := teardown.ContractLine(), "treerig-teardown-run 1"; got != want {
		t.Fatalf("ContractLine() = %q, want %q", got, want)
	}
	if teardown.ContractNumber != 1 {
		t.Fatalf("ContractNumber = %d; this build speaks contract 1", teardown.ContractNumber)
	}
}
