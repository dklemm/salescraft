package command

import "context"

// RedateJSON is redateJSON, for the property test in clock_test.go.
var RedateJSON = redateJSON

// Slot is Command.slot, for the test of MaxConcurrent in concurrency_test.go.
func Slot(ctx context.Context, c Command) (func(), error) { return c.slot(ctx) }

// ProposalLines is proposalLines, for the property test in propose_test.go.
var ProposalLines = proposalLines
