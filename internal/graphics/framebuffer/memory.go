package framebuffer

import (
	"fmt"
	"math"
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

// DrawLine paints an inclusive Bresenham segment.
func (b *Buffer) DrawLine(x1, y1, x2, y2 int, color uint32, clip Rect) {
	clip = intersect(clip, Rect{0, 0, b.width, b.height})
	b.mu.Lock()
	dx, dy := absInt(x2-x1), -absInt(y2-y1)
	stepX, stepY := -1, -1
	if x1 < x2 {
		stepX = 1
	}
	if y1 < y2 {
		stepY = 1
	}
	err := dx + dy
	for {
		b.paintPixel(x1, y1, color, clip)
		if x1 == x2 && y1 == y2 {
			break
		}
		double := 2 * err
		if double >= dy {
			err += dy
			x1 += stepX
		}
		if double <= dx {
			err += dx
			y1 += stepY
		}
	}
	b.sequence++
	b.mu.Unlock()
}

func (b *Buffer) DrawRect(x, y, width, height int, color uint32, clip Rect) {
	if width < 0 || height < 0 {
		return
	}
	b.DrawLine(x, y, x+width, y, color, clip)
	b.DrawLine(x, y+height, x+width, y+height, color, clip)
	b.DrawLine(x, y, x, y+height, color, clip)
	b.DrawLine(x+width, y, x+width, y+height, color, clip)
}

// FillTriangle rasterizes a solid triangle using edge functions.
func (b *Buffer) FillTriangle(x1, y1, x2, y2, x3, y3 int, color uint32, clip Rect) {
	area := intersect(clip, Rect{0, 0, b.width, b.height}, Rect{X: min(x1, min(x2, x3)), Y: min(y1, min(y2, y3)), Width: max(x1, max(x2, x3)) - min(x1, min(x2, x3)) + 1, Height: max(y1, max(y2, y3)) - min(y1, min(y2, y3)) + 1})
	b.mu.Lock()
	orientation := edge(x1, y1, x2, y2, x3, y3)
	for y := area.Y; y < area.Y+area.Height; y++ {
		for x := area.X; x < area.X+area.Width; x++ {
			a, c, d := edge(x1, y1, x2, y2, x, y), edge(x2, y2, x3, y3, x, y), edge(x3, y3, x1, y1, x, y)
			if (orientation >= 0 && a >= 0 && c >= 0 && d >= 0) || (orientation < 0 && a <= 0 && c <= 0 && d <= 0) {
				b.paintPixel(x, y, color, clip)
			}
		}
	}
	b.sequence++
	b.mu.Unlock()
}

// FillArc paints an elliptical pie sector. Angles follow MIDP: zero points
// right, positive values sweep counter-clockwise, and negative values clockwise.
func (b *Buffer) FillArc(x, y, width, height, startAngle, arcAngle int, color uint32, clip Rect) {
	if width <= 0 || height <= 0 || arcAngle == 0 {
		return
	}
	area := intersect(Rect{x, y, width, height}, clip, Rect{0, 0, b.width, b.height})
	if area.Width <= 0 || area.Height <= 0 {
		return
	}
	centerX := float64(x) + float64(width)/2
	centerY := float64(y) + float64(height)/2
	radiusX := float64(width) / 2
	radiusY := float64(height) / 2
	full := arcAngle >= 360 || arcAngle <= -360
	normalize := func(angle float64) float64 {
		angle = math.Mod(angle, 360)
		if angle < 0 {
			angle += 360
		}
		return angle
	}
	insideSweep := func(angle float64) bool {
		if full {
			return true
		}
		if arcAngle > 0 {
			return normalize(angle-float64(startAngle)) <= float64(arcAngle)
		}
		return normalize(float64(startAngle)-angle) <= float64(-arcAngle)
	}

	b.mu.Lock()
	for py := area.Y; py < area.Y+area.Height; py++ {
		for px := area.X; px < area.X+area.Width; px++ {
			dx := (float64(px) + 0.5 - centerX) / radiusX
			dy := (float64(py) + 0.5 - centerY) / radiusY
			if dx*dx+dy*dy > 1 {
				continue
			}
			angle := math.Atan2(-dy, dx) * 180 / math.Pi
			if insideSweep(angle) {
				b.paintPixel(px, py, color, clip)
			}
		}
	}
	b.sequence++
	b.mu.Unlock()
}

// FillPolygon fills convex or concave polygons using the even-odd rule.
func (b *Buffer) FillPolygon(xPoints, yPoints []int, color uint32, clip Rect) {
	if len(xPoints) < 3 || len(xPoints) != len(yPoints) {
		return
	}
	minX, maxX, minY, maxY := xPoints[0], xPoints[0], yPoints[0], yPoints[0]
	for index := 1; index < len(xPoints); index++ {
		minX, maxX = min(minX, xPoints[index]), max(maxX, xPoints[index])
		minY, maxY = min(minY, yPoints[index]), max(maxY, yPoints[index])
	}
	area := intersect(Rect{minX, minY, maxX - minX + 1, maxY - minY + 1}, clip, Rect{0, 0, b.width, b.height})
	b.mu.Lock()
	for y := area.Y; y < area.Y+area.Height; y++ {
		for x := area.X; x < area.X+area.Width; x++ {
			inside := false
			previous := len(xPoints) - 1
			for current := range xPoints {
				y1, y2 := yPoints[current], yPoints[previous]
				if (y1 > y) != (y2 > y) {
					intersectionX := float64(xPoints[previous]-xPoints[current])*float64(y-y1)/float64(y2-y1) + float64(xPoints[current])
					if float64(x) < intersectionX {
						inside = !inside
					}
				}
				previous = current
			}
			if inside {
				b.paintPixel(x, y, color, clip)
			}
		}
	}
	b.sequence++
	b.mu.Unlock()
}

func (b *Buffer) paintPixel(x, y int, color uint32, clip Rect) {
	if x < clip.X || y < clip.Y || x >= clip.X+clip.Width || y >= clip.Y+clip.Height {
		return
	}
	offset := (y*b.width + x) * 4
	b.pixels[offset], b.pixels[offset+1], b.pixels[offset+2], b.pixels[offset+3] = byte(color>>16), byte(color>>8), byte(color), 0xff
}

func edge(x1, y1, x2, y2, x, y int) int { return (x-x1)*(y2-y1) - (y-y1)*(x2-x1) }
func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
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
