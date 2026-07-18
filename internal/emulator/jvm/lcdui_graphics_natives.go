package jvm

import (
	"context"
	"fmt"
	"sync"

	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
)

type graphicsContext struct {
	target      *framebuffer.Buffer
	color       uint32
	clip        framebuffer.Rect
	translateX  int
	translateY  int
}

// GraphicsStore owns mutable Java ME drawing state while the framebuffer owns
// pixels. Neither SDL nor Flutter is visible at this boundary.
type GraphicsStore struct {
	mu       sync.Mutex
	contexts map[Reference]*graphicsContext
}

func NewGraphicsStore() *GraphicsStore {
	return &GraphicsStore{contexts: make(map[Reference]*graphicsContext)}
}

func (s *GraphicsStore) create(heap *Heap, target *framebuffer.Buffer) (Reference, error) {
	reference, err := heap.AllocateObject("javax/microedition/lcdui/Graphics")
	if err != nil {
		return 0, err
	}
	width, height := target.Dimensions()
	s.mu.Lock()
	s.contexts[reference] = &graphicsContext{target: target, clip: framebuffer.Rect{Width: width, Height: height}}
	s.mu.Unlock()
	return reference, nil
}

func (s *GraphicsStore) with(reference Reference, action func(*graphicsContext) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	graphics := s.contexts[reference]
	if graphics == nil {
		return fmt.Errorf("unknown LCDUI Graphics reference %d", reference)
	}
	return action(graphics)
}

// RegisterLCDUIGraphicsNatives installs the first real screen drawing path.
func RegisterLCDUIGraphicsNatives(registry *NativeRegistry, images *ImageStore, graphics *GraphicsStore, screen *framebuffer.Buffer) error {
	if registry == nil || images == nil || graphics == nil || screen == nil {
		return fmt.Errorf("LCDUI graphics dependencies are required")
	}
	register := func(key MethodKey, method NativeMethod) error { return registry.Register(key, method) }
	if err := register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "getGraphics", "()Ljavax/microedition/lcdui/Graphics;"}, func(_ context.Context, machine *Machine, _ Reference, _ []Value) (NativeResult, error) {
		reference, err := graphics.create(machine.Heap, screen)
		return NativeResult{Value: ReferenceValue(reference), HasValue: err == nil}, err
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "setColor", "(I)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		color, _ := arguments[0].Int32()
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error { state.color = uint32(color) & 0xffffff; return nil })
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "setColor", "(III)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		red, _ := arguments[0].Int32()
		green, _ := arguments[1].Int32()
		blue, _ := arguments[2].Int32()
		if red < 0 || red > 255 || green < 0 || green > 255 || blue < 0 || blue > 255 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "color component outside 0..255"}
		}
		color := uint32(red)<<16 | uint32(green)<<8 | uint32(blue)
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error { state.color = color; return nil })
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "setClip", "(IIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		x, y, width, height := fourInts(arguments)
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.clip = framebuffer.Rect{X: x + state.translateX, Y: y + state.translateY, Width: max(0, width), Height: max(0, height)}
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "clipRect", "(IIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		x, y, width, height := fourInts(arguments)
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.clip = intersectGraphics(state.clip, framebuffer.Rect{X: x + state.translateX, Y: y + state.translateY, Width: max(0, width), Height: max(0, height)})
			return nil
		})
	}); err != nil {
		return err
	}
	for name, dimension := range map[string]func(*graphicsContext) int{
		"getClipX":      func(state *graphicsContext) int { return state.clip.X - state.translateX },
		"getClipY":      func(state *graphicsContext) int { return state.clip.Y - state.translateY },
		"getClipWidth":  func(state *graphicsContext) int { return state.clip.Width },
		"getClipHeight": func(state *graphicsContext) int { return state.clip.Height },
	} {
		name, dimension := name, dimension
		if err := register(MethodKey{"javax/microedition/lcdui/Graphics", name, "()I"}, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (result NativeResult, err error) {
			err = graphics.with(receiver, func(state *graphicsContext) error { result = NativeResult{Value: IntValue(int32(dimension(state))), HasValue: true}; return nil })
			return result, err
		}); err != nil {
			return err
		}
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "translate", "(II)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		x, _ := arguments[0].Int32()
		y, _ := arguments[1].Int32()
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error { state.translateX += int(x); state.translateY += int(y); return nil })
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "fillRect", "(IIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		x, y, width, height := fourInts(arguments)
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.FillRect(x+state.translateX, y+state.translateY, width, height, state.color, state.clip)
			return nil
		})
	}); err != nil {
		return err
	}
	return register(MethodKey{"javax/microedition/lcdui/Graphics", "drawImage", "(Ljavax/microedition/lcdui/Image;III)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		imageReference, _ := arguments[0].Reference()
		image, err := images.Get(imageReference)
		if err != nil {
			return NativeResult{}, err
		}
		x, _ := arguments[1].Int32()
		y, _ := arguments[2].Int32()
		anchor, _ := arguments[3].Int32()
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			drawX, drawY := anchored(int(x), int(y), image.Width(), image.Height(), int(anchor))
			state.target.DrawBitmap(image, drawX+state.translateX, drawY+state.translateY, state.clip)
			return nil
		})
	})
}

func fourInts(arguments []Value) (int, int, int, int) {
	values := [4]int{}
	for index := range values {
		value, _ := arguments[index].Int32()
		values[index] = int(value)
	}
	return values[0], values[1], values[2], values[3]
}

func intersectGraphics(left, right framebuffer.Rect) framebuffer.Rect {
	x1, y1 := max(left.X, right.X), max(left.Y, right.Y)
	x2, y2 := min(left.X+left.Width, right.X+right.Width), min(left.Y+left.Height, right.Y+right.Height)
	return framebuffer.Rect{X: x1, Y: y1, Width: max(0, x2-x1), Height: max(0, y2-y1)}
}

func anchored(x, y, width, height, anchor int) (int, int) {
	if anchor&1 != 0 { // HCENTER
		x -= width / 2
	} else if anchor&8 != 0 { // RIGHT
		x -= width
	}
	if anchor&2 != 0 { // VCENTER
		y -= height / 2
	} else if anchor&32 != 0 { // BOTTOM
		y -= height
	}
	return x, y
}
