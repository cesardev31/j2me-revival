package rms

import (
	"context"
	"errors"
	"testing"

	"github.com/j2me-revival/j2me-revival/internal/storage/memory"
)

func TestServicePersistsRecordsAcrossInstances(t *testing.T) {
	ctx := context.Background()
	backend := memory.New()
	first, err := New(backend, "suite")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Open(ctx, "save", true); err != nil {
		t.Fatal(err)
	}
	id, err := first.Add(ctx, "save", []byte{1, 2, 3})
	if err != nil || id != 1 {
		t.Fatalf("Add = %d, %v; want ID 1", id, err)
	}
	if err := first.Set(ctx, "save", id, []byte{4, 5}); err != nil {
		t.Fatal(err)
	}

	second, _ := New(backend, "suite")
	if err := second.Open(ctx, "save", false); err != nil {
		t.Fatal(err)
	}
	data, err := second.Get("save", 1)
	if err != nil || len(data) != 2 || data[0] != 4 {
		t.Fatalf("persisted record = %v, %v; want [4 5]", data, err)
	}
	count, _ := second.Count("save")
	if count != 1 {
		t.Fatalf("record count = %d, want 1", count)
	}
}

func TestServiceReportsSpecificMissingTargets(t *testing.T) {
	ctx := context.Background()
	service, _ := New(memory.New(), "suite")
	if err := service.Open(ctx, "missing", false); err == nil {
		t.Fatal("Open missing store succeeded")
	} else {
		var target *StoreNotFoundError
		if !errors.As(err, &target) {
			t.Fatalf("Open error = %T, want StoreNotFoundError", err)
		}
	}
	if err := service.Open(ctx, "save", true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get("save", 99); err == nil {
		t.Fatal("Get missing record succeeded")
	} else {
		var target *RecordNotFoundError
		if !errors.As(err, &target) {
			t.Fatalf("Get error = %T, want RecordNotFoundError", err)
		}
	}
}

func TestServiceIsolatesSuites(t *testing.T) {
	ctx := context.Background()
	backend := memory.New()
	first, _ := New(backend, "suite-a")
	second, _ := New(backend, "suite-b")
	if err := first.Open(ctx, "save", true); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Add(ctx, "save", []byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := second.Open(ctx, "save", true); err != nil {
		t.Fatal(err)
	}
	count, _ := second.Count("save")
	if count != 0 {
		t.Fatalf("suite-b count = %d, want isolated empty store", count)
	}
}
