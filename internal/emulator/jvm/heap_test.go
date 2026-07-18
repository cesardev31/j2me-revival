package jvm

import "testing"

func TestHeapStoresFieldsBehindStableReferences(t *testing.T) {
	heap := NewHeap()
	reference, err := heap.AllocateObject("example/Game")
	if err != nil {
		t.Fatalf("AllocateObject returned an error: %v", err)
	}
	key := FieldKey{Owner: "example/Game", Name: "score", Descriptor: "I"}
	if err := heap.PutField(reference, key, IntValue(42)); err != nil {
		t.Fatalf("PutField returned an error: %v", err)
	}
	value, found, err := heap.GetField(reference, key)
	if err != nil || !found {
		t.Fatalf("GetField = found %v, error %v", found, err)
	}
	score, err := value.Int32()
	if err != nil || score != 42 {
		t.Fatalf("score = %d, %v; want 42", score, err)
	}
}

func TestHeapCopiesByteArrays(t *testing.T) {
	heap := NewHeap()
	original := []byte{1, 2, 3}
	reference := heap.AllocateByteArray(original)
	original[0] = 9
	first, err := heap.ByteArray(reference)
	if err != nil {
		t.Fatalf("ByteArray returned an error: %v", err)
	}
	first[1] = 9
	second, _ := heap.ByteArray(reference)
	if second[0] != 1 || second[1] != 2 {
		t.Fatalf("heap bytes were mutated through caller slices: %v", second)
	}
}

func TestHeapArrayCopySupportsOverlappingRanges(t *testing.T) {
	heap := NewHeap()
	reference := heap.AllocateByteArray([]byte{1, 2, 3, 4})
	if err := heap.ArrayCopy(reference, 0, reference, 1, 3); err != nil {
		t.Fatal(err)
	}
	contents, err := heap.ByteArray(reference)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{1, 1, 2, 3}
	for index := range want {
		if contents[index] != want[index] {
			t.Fatalf("ArrayCopy result = %v, want %v", contents, want)
		}
	}
}
