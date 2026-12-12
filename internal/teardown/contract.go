package teardown

import "fmt"

// ContractNumber is the number of the `teardown run` contract this build
// speaks and answers to `teardown run --contract` (docs/design/teardown.md,
// "The `teardown run` contract (#210)"). A change to the contract's form,
// exit codes or streams is a new number, and an old number is never reused.
// The gate's probe compares the pin's answer with it.
const ContractNumber = 1

// ContractName is the word before the number in the probe's answer.
const ContractName = "treerig-teardown-run"

// ContractLine is the one line `teardown run --contract` prints, without its
// newline: the contract's name and number.
func ContractLine() string { return fmt.Sprintf("%s %d", ContractName, ContractNumber) }
