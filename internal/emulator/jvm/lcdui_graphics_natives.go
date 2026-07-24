package jvm

import (
	"context"
	"fmt"
	"sync"
	"unicode/utf16"

	"github.com/j2me-revival/j2me-revival/api"
	"github.com/j2me-revival/j2me-revival/internal/graphics/bitmap"
	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
)

// FramePublisher receives immutable snapshots at Java ME presentation points.
type FramePublisher interface{ Publish(api.Frame) }

type graphicsContext struct {
	target     *framebuffer.Buffer
	color      uint32
	font       Reference
	clip       framebuffer.Rect
	translateX int
	translateY int
}

// GraphicsStore owns mutable Java ME drawing state while the framebuffer owns
// pixels. Neither SDL nor Flutter is visible at this boundary.
type GraphicsStore struct {
	mu             sync.Mutex
	contexts       map[Reference]*graphicsContext
	canvasGraphics map[Reference]Reference
}

var (
	graphicsOwnerKey = FieldKey{Owner: "j2me/internal/GraphicsStore", Name: "graphics", Descriptor: "Ljavax/microedition/lcdui/Graphics;"}
	graphicsFontKey  = FieldKey{Owner: "j2me/internal/GraphicsStore", Name: "font", Descriptor: "Ljavax/microedition/lcdui/Font;"}
)

func NewGraphicsStore() *GraphicsStore {
	return &GraphicsStore{contexts: make(map[Reference]*graphicsContext), canvasGraphics: make(map[Reference]Reference)}
}

func (s *GraphicsStore) Sweep(dead []Reference) {
	deadSet := make(map[Reference]struct{}, len(dead))
	for _, reference := range dead {
		deadSet[reference] = struct{}{}
	}
	s.mu.Lock()
	for reference := range deadSet {
		delete(s.contexts, reference)
	}
	for owner, graphics := range s.canvasGraphics {
		_, ownerDead := deadSet[owner]
		_, graphicsDead := deadSet[graphics]
		if ownerDead || graphicsDead {
			delete(s.canvasGraphics, owner)
		}
	}
	s.mu.Unlock()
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

func (s *GraphicsStore) forCanvas(heap *Heap, canvas Reference, target *framebuffer.Buffer) (Reference, error) {
	s.mu.Lock()
	reference := s.canvasGraphics[canvas]
	s.mu.Unlock()
	if reference != 0 {
		return reference, nil
	}
	reference, err := s.create(heap, target)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	if existing := s.canvasGraphics[canvas]; existing != 0 {
		reference = existing
	} else {
		s.canvasGraphics[canvas] = reference
	}
	s.mu.Unlock()
	if err := heap.PutField(canvas, graphicsOwnerKey, ReferenceValue(reference)); err != nil {
		return 0, err
	}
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
func RegisterLCDUIGraphicsNatives(registry *NativeRegistry, images *ImageStore, graphics *GraphicsStore, screen *framebuffer.Buffer, publishers ...FramePublisher) error {
	if registry == nil || images == nil || graphics == nil || screen == nil {
		return fmt.Errorf("LCDUI graphics dependencies are required")
	}
	register := func(key MethodKey, method NativeMethod) error { return registry.Register(key, method) }
	if err := register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "setFullScreenMode", "(Z)V"}, func(_ context.Context, _ *Machine, _ Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	repaint := func(ctx context.Context, machine *Machine, receiver Reference) (NativeResult, error) {
		graphicsReference, err := graphics.forCanvas(machine.Heap, receiver, screen)
		if err != nil {
			return NativeResult{}, err
		}
		className, err := machine.Heap.ClassName(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		class, method, err := machine.resolveMethod(ctx, className, "paint", "(Ljavax/microedition/lcdui/Graphics;)V")
		if err != nil {
			return NativeResult{}, err
		}
		execution, err := machine.Start(ctx, class, method, []Value{ReferenceValue(receiver), ReferenceValue(graphicsReference)})
		if err != nil {
			return NativeResult{}, err
		}
		// Some MIDP games repaint a large off-screen surface (Prince of Persia
		// uses 640x360 even on a 240x320 device). Keep the normal lifecycle
		// budget bounded, but allow one paint pass enough instructions to finish.
		result, err := execution.Run(ctx, 50_000_000)
		if err != nil {
			return NativeResult{}, err
		}
		if result.Reason != StopReturned {
			return NativeResult{}, fmt.Errorf("paint exceeded execution budget")
		}
		if len(publishers) > 0 && publishers[0] != nil {
			frame, err := screen.Snapshot()
			if err != nil {
				return NativeResult{}, err
			}
			publishers[0].Publish(frame)
		}
		return NativeResult{}, nil
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Canvas", "repaint", "()V"}, func(ctx context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return repaint(ctx, machine, receiver)
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Canvas", "repaint", "(IIII)V"}, func(ctx context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return repaint(ctx, machine, receiver)
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Canvas", "serviceRepaints", "()V"}, func(_ context.Context, _ *Machine, _ Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "getGraphics", "()Ljavax/microedition/lcdui/Graphics;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		reference, err := graphics.forCanvas(machine.Heap, receiver, screen)
		return NativeResult{Value: ReferenceValue(reference), HasValue: err == nil}, err
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "flushGraphics", "()V"}, func(_ context.Context, _ *Machine, _ Reference, _ []Value) (NativeResult, error) {
		if len(publishers) > 0 && publishers[0] != nil {
			frame, err := screen.Snapshot()
			if err != nil {
				return NativeResult{}, err
			}
			publishers[0].Publish(frame)
		}
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Image", "getGraphics", "()Ljavax/microedition/lcdui/Graphics;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		surface, mutable := images.surface(receiver)
		if !mutable {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalStateException", Message: "image is immutable"}
		}
		reference, err := graphics.forCanvas(machine.Heap, receiver, surface)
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
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "setFont", "(Ljavax/microedition/lcdui/Font;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		font, _ := arguments[0].Reference()
		if err := machine.Heap.PutField(receiver, graphicsFontKey, ReferenceValue(font)); err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.font = font
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "drawString", "(Ljava/lang/String;III)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		textReference, _ := arguments[0].Reference()
		if textReference == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "text is null"}
		}
		text, err := machine.Heap.String(textReference)
		if err != nil {
			return NativeResult{}, err
		}
		x, _ := arguments[1].Int32()
		y, _ := arguments[2].Int32()
		anchor, _ := arguments[3].Int32()
		drawX, drawY := int(x), int(y)
		width := len(utf16.Encode([]rune(text))) * 6
		if anchor&8 != 0 { // RIGHT
			drawX -= width
		} else if anchor&1 != 0 { // HCENTER
			drawX -= width / 2
		}
		if anchor&32 != 0 || anchor&64 != 0 { // BOTTOM or BASELINE
			drawY -= 7
		} else if anchor&2 != 0 { // VCENTER
			drawY -= 3
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.DrawText5x7(text, drawX+state.translateX, drawY+state.translateY, state.color, state.clip)
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "drawSubstring", "(Ljava/lang/String;IIIII)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		textReference, _ := arguments[0].Reference()
		text, err := machine.Heap.String(textReference)
		if err != nil {
			return NativeResult{}, err
		}
		offset, _ := arguments[1].Int32()
		length, _ := arguments[2].Int32()
		x, _ := arguments[3].Int32()
		y, _ := arguments[4].Int32()
		anchor, _ := arguments[5].Int32()
		units := utf16.Encode([]rune(text))
		if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(len(units)) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "invalid drawSubstring range"}
		}
		drawn := string(utf16.Decode(units[offset : offset+length]))
		width := int(length) * 6
		drawX, drawY := int(x), int(y)
		if anchor&8 != 0 { // RIGHT
			drawX -= width
		} else if anchor&1 != 0 { // HCENTER
			drawX -= width / 2
		}
		if anchor&32 != 0 || anchor&64 != 0 { // BOTTOM or BASELINE
			drawY -= 7
		} else if anchor&2 != 0 { // VCENTER
			drawY -= 3
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.DrawText5x7(drawn, drawX+state.translateX, drawY+state.translateY, state.color, state.clip)
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"com/nokia/mid/ui/DirectUtils", "getDirectGraphics", "(Ljavax/microedition/lcdui/Graphics;)Lcom/nokia/mid/ui/DirectGraphics;"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		reference, err := arguments[0].Reference()
		return NativeResult{Value: ReferenceValue(reference), HasValue: err == nil}, err
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"com/nokia/mid/ui/DirectGraphics", "setARGBColor", "(I)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		color, _ := arguments[0].Int32()
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.color = uint32(color) & 0xffffff
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"com/nokia/mid/ui/DirectGraphics", "fillPolygon", "([II[IIII)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		xArray, _ := arguments[0].Reference()
		xOffset, _ := arguments[1].Int32()
		yArray, _ := arguments[2].Reference()
		yOffset, _ := arguments[3].Int32()
		points, _ := arguments[4].Int32()
		color, _ := arguments[5].Int32()
		if points < 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "negative polygon point count"}
		}
		xPoints, yPoints := make([]int, points), make([]int, points)
		for index := int32(0); index < points; index++ {
			xValue, xComponent, xErr := machine.Heap.ArrayLoad(xArray, xOffset+index)
			yValue, yComponent, yErr := machine.Heap.ArrayLoad(yArray, yOffset+index)
			if xErr != nil || yErr != nil || xComponent != "I" || yComponent != "I" {
				return NativeResult{}, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "polygon coordinates outside int[]"}
			}
			x, _ := xValue.Int32()
			y, _ := yValue.Int32()
			xPoints[index], yPoints[index] = int(x), int(y)
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			for index := range xPoints {
				xPoints[index] += state.translateX
				yPoints[index] += state.translateY
			}
			state.target.FillPolygon(xPoints, yPoints, uint32(color)&0xffffff, state.clip)
			return nil
		})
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
		"getTranslateX": func(state *graphicsContext) int { return state.translateX },
		"getTranslateY": func(state *graphicsContext) int { return state.translateY },
	} {
		name, dimension := name, dimension
		if err := register(MethodKey{"javax/microedition/lcdui/Graphics", name, "()I"}, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (result NativeResult, err error) {
			err = graphics.with(receiver, func(state *graphicsContext) error {
				result = NativeResult{Value: IntValue(int32(dimension(state))), HasValue: true}
				return nil
			})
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
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "drawRGB", "([IIIIIIIZ)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		array, _ := arguments[0].Reference()
		offset, _ := arguments[1].Int32()
		scanLength, _ := arguments[2].Int32()
		x, _ := arguments[3].Int32()
		y, _ := arguments[4].Int32()
		width, _ := arguments[5].Int32()
		height, _ := arguments[6].Int32()
		processAlpha, _ := arguments[7].Int32()
		if width < 0 || height < 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "negative drawRGB dimensions"}
		}
		if width == 0 || height == 0 {
			return NativeResult{}, nil
		}
		packed := make([]int32, int(width)*int(height))
		for row := int32(0); row < height; row++ {
			for column := int32(0); column < width; column++ {
				sourceIndex := offset + row*scanLength + column
				value, component, err := machine.Heap.ArrayLoad(array, sourceIndex)
				if err != nil || component != "I" {
					return NativeResult{}, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "drawRGB source range outside int[]"}
				}
				pixel, err := value.Int32()
				if err != nil {
					return NativeResult{}, err
				}
				packed[int(row)*int(width)+int(column)] = pixel
			}
		}
		image, err := bitmap.FromARGB(packed, int(width), int(height), processAlpha != 0)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.DrawBitmap(image, int(x)+state.translateX, int(y)+state.translateY, state.clip)
			return nil
		})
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
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "drawLine", "(IIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		x1, y1, x2, y2 := fourInts(arguments)
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.DrawLine(x1+state.translateX, y1+state.translateY, x2+state.translateX, y2+state.translateY, state.color, state.clip)
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "drawRect", "(IIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		x, y, width, height := fourInts(arguments)
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.DrawRect(x+state.translateX, y+state.translateY, width, height, state.color, state.clip)
			return nil
		})
	}); err != nil {
		return err
	}
	for _, method := range []MethodKey{
		{"javax/microedition/lcdui/Graphics", "fillRoundRect", "(IIIIII)V"},
		{"javax/microedition/lcdui/Graphics", "drawRoundRect", "(IIIIII)V"},
	} {
		method := method
		if err := register(method, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
			x, y, width, height := fourInts(arguments)
			return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
				if method.Name == "fillRoundRect" {
					state.target.FillRect(x+state.translateX, y+state.translateY, width, height, state.color, state.clip)
				} else {
					state.target.DrawRect(x+state.translateX, y+state.translateY, width, height, state.color, state.clip)
				}
				return nil
			})
		}); err != nil {
			return err
		}
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "fillTriangle", "(IIIIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		values := [6]int{}
		for index := range values {
			value, _ := arguments[index].Int32()
			values[index] = int(value)
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.FillTriangle(values[0]+state.translateX, values[1]+state.translateY, values[2]+state.translateX, values[3]+state.translateY, values[4]+state.translateX, values[5]+state.translateY, state.color, state.clip)
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "fillArc", "(IIIIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		values := [6]int{}
		for index := range values {
			value, _ := arguments[index].Int32()
			values[index] = int(value)
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			state.target.FillArc(values[0]+state.translateX, values[1]+state.translateY, values[2], values[3], values[4], values[5], state.color, state.clip)
			return nil
		})
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/lcdui/Graphics", "drawImage", "(Ljavax/microedition/lcdui/Image;III)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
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
	}); err != nil {
		return err
	}
	return register(MethodKey{"javax/microedition/lcdui/Graphics", "drawRegion", "(Ljavax/microedition/lcdui/Image;IIIIIIII)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		imageReference, _ := arguments[0].Reference()
		image, err := images.Get(imageReference)
		if err != nil {
			return NativeResult{}, err
		}
		sourceX, _ := arguments[1].Int32()
		sourceY, _ := arguments[2].Int32()
		width, _ := arguments[3].Int32()
		height, _ := arguments[4].Int32()
		transform, _ := arguments[5].Int32()
		x, _ := arguments[6].Int32()
		y, _ := arguments[7].Int32()
		anchor, _ := arguments[8].Int32()
		region, err := image.Region(int(sourceX), int(sourceY), int(width), int(height), int(transform))
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: err.Error()}
		}
		return NativeResult{}, graphics.with(receiver, func(state *graphicsContext) error {
			drawX, drawY := anchored(int(x), int(y), region.Width(), region.Height(), int(anchor))
			state.target.DrawBitmap(region, drawX+state.translateX, drawY+state.translateY, state.clip)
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
