// Package scheduler defines cooperative VM scheduling contracts.
package scheduler

import "context"

// Task is a schedulable unit of emulated work.
type Task interface {
	ID() uint64
	RunSlice(context.Context) error
}

// Scheduler controls tasks without knowing CPU implementation details.
type Scheduler interface {
	Add(Task) error
	Remove(uint64) error
	Tick(context.Context) error
	Reset() error
}
