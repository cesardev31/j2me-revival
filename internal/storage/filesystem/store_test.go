package filesystem

import (
	"context"
	"io"
	"testing"
)

func TestStorePersistsAtomicWrites(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writer, err := store.Create(context.Background(), "rms/suite/save")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("progress")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := store.Open(context.Background(), "rms/suite/save")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	contents, err := io.ReadAll(reader)
	if err != nil || string(contents) != "progress" {
		t.Fatalf("contents = %q, %v; want progress", contents, err)
	}
}

func TestStoreRejectsPathTraversal(t *testing.T) {
	store, _ := New(t.TempDir())
	if _, err := store.Create(context.Background(), "../escape"); err == nil {
		t.Fatal("expected traversal path to fail")
	}
}
