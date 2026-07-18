package jvm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"testing"
)

func TestResourceNativesReadClassRelativeResource(t *testing.T) {
	registry := NewNativeRegistry()
	provider := memoryResources{"pkg/data.bin": []byte{10, 20, 30}}
	if err := RegisterResourceNatives(registry, provider); err != nil {
		t.Fatalf("RegisterResourceNatives returned an error: %v", err)
	}
	machine := NewMachine(mapLoader{}, NewHeap(), registry)
	classObject := machine.Heap.AllocateClassObject("pkg/Game")
	pathReference := machine.Heap.AllocateString("data.bin")
	open, _ := registry.lookup(MethodKey{"java/lang/Class", "getResourceAsStream", "(Ljava/lang/String;)Ljava/io/InputStream;"})
	opened, err := open(context.Background(), machine, classObject, []Value{ReferenceValue(pathReference)})
	if err != nil {
		t.Fatalf("getResourceAsStream returned an error: %v", err)
	}
	stream, _ := opened.Value.Reference()
	destination := machine.Heap.AllocateByteArray(make([]byte, 3))
	read, _ := registry.lookup(MethodKey{"java/io/InputStream", "read", "([BII)I"})
	result, err := read(context.Background(), machine, stream, []Value{ReferenceValue(destination), IntValue(0), IntValue(3)})
	if err != nil {
		t.Fatalf("InputStream.read returned an error: %v", err)
	}
	count, _ := result.Value.Int32()
	contents, _ := machine.Heap.ByteArray(destination)
	if count != 3 || !bytes.Equal(contents, []byte{10, 20, 30}) {
		t.Fatalf("read %d bytes %v, want 3 bytes [10 20 30]", count, contents)
	}
}

func TestResourceNativeReturnsNullWhenMissing(t *testing.T) {
	registry := NewNativeRegistry()
	if err := RegisterResourceNatives(registry, memoryResources{}); err != nil {
		t.Fatal(err)
	}
	machine := NewMachine(mapLoader{}, NewHeap(), registry)
	classObject := machine.Heap.AllocateClassObject("Game")
	pathReference := machine.Heap.AllocateString("missing")
	open, _ := registry.lookup(MethodKey{"java/lang/Class", "getResourceAsStream", "(Ljava/lang/String;)Ljava/io/InputStream;"})
	result, err := open(context.Background(), machine, classObject, []Value{ReferenceValue(pathReference)})
	if err != nil {
		t.Fatalf("getResourceAsStream returned an error: %v", err)
	}
	reference, _ := result.Value.Reference()
	if reference != 0 {
		t.Fatalf("missing resource returned reference %d, want null", reference)
	}
}

func TestResourceNativeReturnsNullForClasspathRoot(t *testing.T) {
	registry := NewNativeRegistry()
	if err := RegisterResourceNatives(registry, memoryResources{}); err != nil {
		t.Fatal(err)
	}
	machine := NewMachine(mapLoader{}, NewHeap(), registry)
	classObject := machine.Heap.AllocateClassObject("Game")
	pathReference := machine.Heap.AllocateString("/")
	open, _ := registry.lookup(MethodKey{"java/lang/Class", "getResourceAsStream", "(Ljava/lang/String;)Ljava/io/InputStream;"})
	result, err := open(context.Background(), machine, classObject, []Value{ReferenceValue(pathReference)})
	if err != nil {
		t.Fatalf("getResourceAsStream returned an error: %v", err)
	}
	reference, _ := result.Value.Reference()
	if reference != 0 {
		t.Fatalf("class-path root returned reference %d, want null", reference)
	}
}

func TestResolveClassResource(t *testing.T) {
	tests := map[string]string{
		"relative.bin":  "pkg/relative.bin",
		"/absolute.bin": "absolute.bin",
		"/":             "",
	}
	for requested, want := range tests {
		got, err := resolveClassResource("pkg/Game", requested)
		if err != nil || got != want {
			t.Fatalf("resolve %q = %q, %v; want %q", requested, got, err, want)
		}
	}
}

type memoryResources map[string][]byte

func (r memoryResources) Open(_ context.Context, name string) (io.ReadCloser, error) {
	contents, found := r[name]
	if !found {
		return nil, fmt.Errorf("%s: %w", name, fs.ErrNotExist)
	}
	return io.NopCloser(bytes.NewReader(contents)), nil
}
