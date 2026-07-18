package framebuffer

import (
	"fmt"
	"sync"

	"github.com/j2me-revival/j2me-revival/api"
	"github.com/j2me-revival/j2me-revival/internal/graphics/bitmap"
)

// Rect is a half-open clipping rectangle in framebuffer coordinates.
type Rect struct{ X, Y, Width, Height int }

// Buffer is a thread-safe canonical RGBA8888 framebuffer.
type Buffer struct {
	mu       sync.RWMutex
	width    int
	height   int
	pixels   []byte
	sequence uint64
}

func New(width, height int) (*Buffer, error) {
	if width <= 0 || height <= 0 || width > (16<<20)/height {
		return nil, fmt.Errorf("invalid framebuffer dimensions %dx%d", width, height)
	}
	return &Buffer{width: width, height: height, pixels: make([]byte, width*height*4)}, nil
}

func (b *Buffer) Dimensions() (int, int) { return b.width, b.height }

func (b *Buffer) Snapshot() (api.Frame, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return api.Frame{Width: b.width, Height: b.height, Stride: b.width * 4, Format: api.PixelFormatRGBA8888, Sequence: b.sequence, Pixels: append([]byte(nil), b.pixels...)}, nil
}

func (b *Buffer) Clear() error {
	b.mu.Lock()
	clear(b.pixels)
	b.sequence++
	b.mu.Unlock()
	return nil
}

// FillRect paints an opaque RGB rectangle intersected with clip.
func (b *Buffer) FillRect(x, y, width, height int, color uint32, clip Rect) {
	area := intersect(Rect{x, y, width, height}, clip, Rect{0, 0, b.width, b.height})
	if area.Width <= 0 || area.Height <= 0 {
		return
	}
	b.mu.Lock()
	for py := area.Y; py < area.Y+area.Height; py++ {
		for px := area.X; px < area.X+area.Width; px++ {
			offset := (py*b.width + px) * 4
			b.pixels[offset] = byte(color >> 16)
			b.pixels[offset+1] = byte(color >> 8)
			b.pixels[offset+2] = byte(color)
			b.pixels[offset+3] = 0xff
		}
	}
	b.sequence++
	b.mu.Unlock()
}

// DrawBitmap alpha-composites an image at its top-left position.
func (b *Buffer) DrawBitmap(source bitmap.Image, x, y int, clip Rect) {
	area := intersect(Rect{x, y, source.Width(), source.Height()}, clip, Rect{0, 0, b.width, b.height})
	if area.Width <= 0 || area.Height <= 0 {
		return
	}
	pixels := source.Pixels()
	b.mu.Lock()
	for py := area.Y; py < area.Y+area.Height; py++ {
		for px := area.X; px < area.X+area.Width; px++ {
			sourceOffset := ((py-y)*source.Width() + px - x) * 4
			destinationOffset := (py*b.width + px) * 4
			alpha := uint32(pixels[sourceOffset+3])
			inverse := 255 - alpha
			for channel := 0; channel < 3; channel++ {
				b.pixels[destinationOffset+channel] = byte((uint32(pixels[sourceOffset+channel])*alpha + uint32(b.pixels[destinationOffset+channel])*inverse + 127) / 255)
			}
			b.pixels[destinationOffset+3] = 0xff
		}
	}
	b.sequence++
	b.mu.Unlock()
}

func intersect(rectangles ...Rect) Rect {
	if len(rectangles) == 0 {
		return Rect{}
	}
	result := rectangles[0]
	for _, next := range rectangles[1:] {
		x1, y1 := max(result.X, next.X), max(result.Y, next.Y)
		x2, y2 := min(result.X+result.Width, next.X+next.Width), min(result.Y+result.Height, next.Y+next.Height)
		result = Rect{X: x1, Y: y1, Width: max(0, x2-x1), Height: max(0, y2-y1)}
	}
	return result
}
