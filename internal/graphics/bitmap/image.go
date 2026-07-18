// Package bitmap contains UI-independent pixel images used by Java ME LCDUI.
package bitmap

import "fmt"

const maxPixels = 16 << 20

// Image is an immutable RGBA8888 bitmap.
type Image struct {
	width  int
	height int
	pixels []byte
}

// FromARGB converts Java ME packed 0xAARRGGBB pixels to canonical RGBA8888.
func FromARGB(source []int32, width, height int, processAlpha bool) (Image, error) {
	if width <= 0 || height <= 0 || width > maxPixels/height {
		return Image{}, fmt.Errorf("invalid image dimensions %dx%d", width, height)
	}
	count := width * height
	if count > maxPixels || len(source) < count {
		return Image{}, fmt.Errorf("image requires %d pixels, received %d", count, len(source))
	}
	pixels := make([]byte, count*4)
	for index, packed := range source[:count] {
		value := uint32(packed)
		offset := index * 4
		pixels[offset] = byte(value >> 16)
		pixels[offset+1] = byte(value >> 8)
		pixels[offset+2] = byte(value)
		pixels[offset+3] = 0xff
		if processAlpha {
			pixels[offset+3] = byte(value >> 24)
		}
	}
	return Image{width: width, height: height, pixels: pixels}, nil
}

func (i Image) Width() int  { return i.width }
func (i Image) Height() int { return i.height }

// Pixels returns a caller-owned copy of the canonical RGBA data.
func (i Image) Pixels() []byte { return append([]byte(nil), i.pixels...) }
