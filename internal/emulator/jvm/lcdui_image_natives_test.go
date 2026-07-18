package jvm

import (
	"bytes"
	"context"
	"testing"
)

func TestCreateRGBImageStoresCanonicalBitmap(t *testing.T) {
	registry := NewNativeRegistry()
	images := NewImageStore()
	if err := RegisterLCDUIImageNatives(registry, images); err != nil {
		t.Fatal(err)
	}
	heap := NewHeap()
	machine := NewMachine(mapLoader{}, heap, registry)
	source, err := heap.AllocateArray("I", 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := heap.ArrayStore(source, 0, IntValue(0x11223344)); err != nil {
		t.Fatal(err)
	}
	if err := heap.ArrayStore(source, 1, IntValue(0x7f010203)); err != nil {
		t.Fatal(err)
	}
	create, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Image", "createRGBImage", "([IIIZ)Ljavax/microedition/lcdui/Image;"})
	result, err := create(context.Background(), machine, 0, []Value{ReferenceValue(source), IntValue(2), IntValue(1), IntValue(1)})
	if err != nil {
		t.Fatal(err)
	}
	reference, _ := result.Value.Reference()
	image, err := images.Get(reference)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x22, 0x33, 0x44, 0x11, 0x01, 0x02, 0x03, 0x7f}
	if image.Width() != 2 || image.Height() != 1 || !bytes.Equal(image.Pixels(), want) {
		t.Fatalf("image = %dx%d %x, want 2x1 %x", image.Width(), image.Height(), image.Pixels(), want)
	}
}
