package engine

import (
	"context"
	"testing"

	"github.com/j2me-revival/j2me-revival/api"
)

func TestRuntimeRejectsStartBeforeLoad(t *testing.T) {
	runtime := New(nil)
	if err := runtime.Start(context.Background()); err == nil {
		t.Fatal("expected Start before LoadJAR to fail")
	}
	if runtime.State() != api.StateIdle {
		t.Fatalf("state = %d; want idle", runtime.State())
	}
}

func TestRuntimeShutdownIsTerminal(t *testing.T) {
	runtime := New(nil)
	if err := runtime.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runtime.State() != api.StateShutdown {
		t.Fatalf("state = %d; want shutdown", runtime.State())
	}
}
