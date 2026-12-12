package teardown_test

import (
	"strings"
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

// The probe's table matches the line by its name and a space, and reads one
// line: the answer has the prefix and no newline of its own.
func TestContractLineShape(t *testing.T) {
	line := teardown.ContractLine()
	if strings.ContainsAny(line, "\r\n") {
		t.Errorf("ContractLine() = %q, want no newline", line)
	}
	if !strings.HasPrefix(line, teardown.ContractName+" ") {
		t.Errorf("ContractLine() = %q, want it to start with %q", line, teardown.ContractName+" ")
	}
}
