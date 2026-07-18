package memory

import (
	"context"
	"io"
	"testing"
)

func TestStoreCommitsCopyOnClose(t *testing.T) {
	store := New()
	writer, err := store.Create(context.Background(), "state")
	if err != nil {
		t.Fatal(err)
	}
	data := []byte{1, 2, 3}
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	data[0] = 9
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := store.Open(context.Background(), "state")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(reader)
	if len(got) != 3 || got[0] != 1 {
		t.Fatalf("stored data = %v, want [1 2 3]", got)
	}
}
