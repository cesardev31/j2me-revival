package jvm

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
)

func TestImageStoreNullReferenceIsCatchableJavaException(t *testing.T) {
	_, err := NewImageStore().Get(0)
	var exception *JavaException
	if !errors.As(err, &exception) || exception.ClassName != "java/lang/NullPointerException" {
		t.Fatalf("Get(0) error = %v, want NullPointerException", err)
	}
}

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

func TestCreateImageFromImageMakesIndependentImmutableCopy(t *testing.T) {
	registry := NewNativeRegistry()
	images := NewImageStore()
	if err := RegisterLCDUIImageNatives(registry, images); err != nil {
		t.Fatal(err)
	}
	heap := NewHeap()
	machine := NewMachine(mapLoader{}, heap, registry)
	sourceReference, _ := heap.AllocateObject("javax/microedition/lcdui/Image")
	surface, _ := framebuffer.New(1, 1)
	surface.FillRect(0, 0, 1, 1, 0x112233, framebuffer.Rect{X: 0, Y: 0, Width: 1, Height: 1})
	images.bindSurface(sourceReference, surface)
	create, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Image", "createImage", "(Ljavax/microedition/lcdui/Image;)Ljavax/microedition/lcdui/Image;"})
	result, err := create(context.Background(), machine, 0, []Value{ReferenceValue(sourceReference)})
	if err != nil {
		t.Fatal(err)
	}
	copyReference, _ := result.Value.Reference()
	surface.FillRect(0, 0, 1, 1, 0xaabbcc, framebuffer.Rect{X: 0, Y: 0, Width: 1, Height: 1})
	copied, err := images.Get(copyReference)
	if err != nil {
		t.Fatal(err)
	}
	if got := copied.Pixels(); !bytes.Equal(got, []byte{0x11, 0x22, 0x33, 0xff}) {
		t.Fatalf("copied pixels changed with source: %x", got)
	}
	if _, mutable := images.surface(copyReference); mutable {
		t.Fatal("copied image must be immutable")
	}
}
