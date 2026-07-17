// Package cpu defines execution contracts for the future virtual CPU.
package cpu

import "context"

// Budget limits a cooperative execution slice.
type Budget struct{ Instructions uint64 }

// Result describes why an execution slice returned.
type Result struct{ Executed uint64 }

// Executor runs bounded CPU work without owning scheduling policy.
type Executor interface {
	Execute(context.Context, Budget) (Result, error)
}
