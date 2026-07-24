package jvm

import (
	"bytes"
	"context"
	"testing"

	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
)

func TestLCDUIGraphicsFillRectWritesScreen(t *testing.T) {
	registry := NewNativeRegistry()
	images := NewImageStore()
	screen, _ := framebuffer.New(4, 3)
	graphics := NewGraphicsStore()
	if err := RegisterLCDUIGraphicsNatives(registry, images, graphics, screen); err != nil {
		t.Fatal(err)
	}
	heap := NewHeap()
	machine := NewMachine(mapLoader{}, heap, registry)
	canvas, _ := heap.AllocateObject("javax/microedition/lcdui/game/GameCanvas")
	getGraphics, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "getGraphics", "()Ljavax/microedition/lcdui/Graphics;"})
	result, err := getGraphics(context.Background(), machine, canvas, nil)
	if err != nil {
		t.Fatal(err)
	}
	reference, _ := result.Value.Reference()
	setColor, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Graphics", "setColor", "(I)V"})
	if _, err := setColor(context.Background(), machine, reference, []Value{IntValue(0x123456)}); err != nil {
		t.Fatal(err)
	}
	fillRect, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Graphics", "fillRect", "(IIII)V"})
	if _, err := fillRect(context.Background(), machine, reference, []Value{IntValue(1), IntValue(1), IntValue(2), IntValue(1)}); err != nil {
		t.Fatal(err)
	}
	frame, _ := screen.Snapshot()
	offset := (1*frame.Width + 1) * 4
	if frame.Pixels[offset] != 0x12 || frame.Pixels[offset+1] != 0x34 || frame.Pixels[offset+2] != 0x56 || frame.Pixels[offset+3] != 0xff {
		t.Fatalf("filled pixel = %x", frame.Pixels[offset:offset+4])
	}
}

func TestGameCanvasGetGraphicsReusesContext(t *testing.T) {
	registry := NewNativeRegistry()
	images := NewImageStore()
	screen, _ := framebuffer.New(4, 3)
	graphics := NewGraphicsStore()
	if err := RegisterLCDUIGraphicsNatives(registry, images, graphics, screen); err != nil {
		t.Fatal(err)
	}
	heap := NewHeap()
	machine := NewMachine(mapLoader{}, heap, registry)
	canvas, _ := heap.AllocateObject("javax/microedition/lcdui/game/GameCanvas")
	getGraphics, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "getGraphics", "()Ljavax/microedition/lcdui/Graphics;"})
	first, err := getGraphics(context.Background(), machine, canvas, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := getGraphics(context.Background(), machine, canvas, nil)
	if err != nil {
		t.Fatal(err)
	}
	firstReference, _ := first.Value.Reference()
	secondReference, _ := second.Value.Reference()
	if firstReference != secondReference {
		t.Fatalf("getGraphics allocated %d then %d", firstReference, secondReference)
	}
	if len(graphics.contexts) != 1 {
		t.Fatalf("graphics contexts = %d, want 1", len(graphics.contexts))
	}
}

func TestMutableImageGraphicsWritesBackToImage(t *testing.T) {
	registry := NewNativeRegistry()
	images := NewImageStore()
	if err := RegisterLCDUIImageNatives(registry, images); err != nil {
		t.Fatal(err)
	}
	screen, _ := framebuffer.New(4, 3)
	if err := RegisterLCDUIGraphicsNatives(registry, images, NewGraphicsStore(), screen); err != nil {
		t.Fatal(err)
	}
	heap := NewHeap()
	machine := NewMachine(mapLoader{}, heap, registry)
	create, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Image", "createImage", "(II)Ljavax/microedition/lcdui/Image;"})
	created, err := create(context.Background(), machine, 0, []Value{IntValue(2), IntValue(2)})
	if err != nil {
		t.Fatal(err)
	}
	imageReference, _ := created.Value.Reference()
	getGraphics, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Image", "getGraphics", "()Ljavax/microedition/lcdui/Graphics;"})
	graphicsResult, err := getGraphics(context.Background(), machine, imageReference, nil)
	if err != nil {
		t.Fatal(err)
	}
	graphicsReference, _ := graphicsResult.Value.Reference()
	setColor, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Graphics", "setColor", "(I)V"})
	_, _ = setColor(context.Background(), machine, graphicsReference, []Value{IntValue(0xabcdef)})
	fillRect, _ := registry.lookup(MethodKey{"javax/microedition/lcdui/Graphics", "fillRect", "(IIII)V"})
	_, _ = fillRect(context.Background(), machine, graphicsReference, []Value{IntValue(0), IntValue(0), IntValue(1), IntValue(1)})
	stored, err := images.Get(imageReference)
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.Pixels()[:4]; !bytes.Equal(got, []byte{0xab, 0xcd, 0xef, 0xff}) {
		t.Fatalf("mutable image pixel = %x", got)
	}
}
