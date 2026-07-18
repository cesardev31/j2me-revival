// Package bootstrap composes an isolated emulator session without depending on
// any desktop or mobile frontend.
package bootstrap

import (
	"context"
	"fmt"

	"github.com/j2me-revival/j2me-revival/api"
	"github.com/j2me-revival/j2me-revival/internal/emulator/jvm"
)

// ProbeResult contains observable execution progress and the latest screen.
type ProbeResult struct {
	Name                    string
	ConstructorInstructions uint64
	ConstructorCompleted    bool
	PendingRunnables        int
	StartInstructions       uint64
	StartCompleted          bool
	RunInstructions         uint64
	RunCompleted            bool
	Boundary                error
	Frame                   api.Frame
}

// Probe runs the first MIDlet lifecycle slice with ephemeral save storage.
func Probe(ctx context.Context, filename string, budget uint64) (ProbeResult, error) {
	if budget == 0 {
		return ProbeResult{}, fmt.Errorf("instruction budget must be positive")
	}
	session, err := OpenSession(ctx, filename, 100_000)
	if err != nil {
		return ProbeResult{}, err
	}
	defer session.Close()
	result := ProbeResult{Name: session.Name, ConstructorInstructions: session.ConstructorInstructions, ConstructorCompleted: true, PendingRunnables: session.PendingRunnables, StartInstructions: session.StartInstructions, StartCompleted: true}
	runResult, runErr := session.RunSlice(ctx, budget)
	result.RunInstructions = runResult.Instructions
	result.RunCompleted = runResult.Reason == jvm.StopReturned
	result.Boundary = runErr
	result.Frame, err = session.Snapshot()
	return result, err
}
