// Package bitmap contains UI-independent pixel images used by Java ME LCDUI.
package bitmap

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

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

// FromRGBA copies canonical pixels into an immutable image.
func FromRGBA(source []byte, width, height, stride int) (Image, error) {
	if width <= 0 || height <= 0 || width > maxPixels/height || stride < width*4 || len(source) < stride*height {
		return Image{}, fmt.Errorf("invalid RGBA image dimensions")
	}
	pixels := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		copy(pixels[y*width*4:(y+1)*width*4], source[y*stride:y*stride+width*4])
	}
	return Image{width: width, height: height, pixels: pixels}, nil
}

// Decode converts a supported encoded image into canonical RGBA8888.
func Decode(encoded []byte) (Image, error) {
	decoded, _, err := image.Decode(bytes.NewReader(encoded))
	if err != nil {
		return Image{}, fmt.Errorf("decode image: %w", err)
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || width > maxPixels/height || width*height > maxPixels {
		return Image{}, fmt.Errorf("invalid decoded image dimensions %dx%d", width, height)
	}
	pixels := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			red, green, blue, alpha := decoded.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			offset := (y*width + x) * 4
			pixels[offset], pixels[offset+1], pixels[offset+2], pixels[offset+3] = byte(red>>8), byte(green>>8), byte(blue>>8), byte(alpha>>8)
		}
	}
	return Image{width: width, height: height, pixels: pixels}, nil
}

func (i Image) Width() int  { return i.width }
func (i Image) Height() int { return i.height }

// Pixels returns a caller-owned copy of the canonical RGBA data.
func (i Image) Pixels() []byte { return append([]byte(nil), i.pixels...) }

// Region extracts and transforms a source rectangle using the MIDP Sprite
// transform constants 0..7.
func (i Image) Region(x, y, width, height, transform int) (Image, error) {
	if x < 0 || y < 0 || width <= 0 || height <= 0 || x+width > i.width || y+height > i.height || transform < 0 || transform > 7 {
		return Image{}, fmt.Errorf("invalid image region or transform")
	}
	outputWidth, outputHeight := width, height
	if transform >= 4 {
		outputWidth, outputHeight = height, width
	}
	pixels := make([]byte, outputWidth*outputHeight*4)
	for destinationY := 0; destinationY < outputHeight; destinationY++ {
		for destinationX := 0; destinationX < outputWidth; destinationX++ {
			sourceX, sourceY := transformedSource(destinationX, destinationY, width, height, transform)
			sourceOffset := ((y+sourceY)*i.width + x + sourceX) * 4
			destinationOffset := (destinationY*outputWidth + destinationX) * 4
			copy(pixels[destinationOffset:destinationOffset+4], i.pixels[sourceOffset:sourceOffset+4])
		}
	}
	return Image{width: outputWidth, height: outputHeight, pixels: pixels}, nil
}

func transformedSource(x, y, width, height, transform int) (int, int) {
	switch transform {
	case 1: // TRANS_MIRROR_ROT180
		return x, height - 1 - y
	case 2: // TRANS_MIRROR
		return width - 1 - x, y
	case 3: // TRANS_ROT180
		return width - 1 - x, height - 1 - y
	case 4: // TRANS_MIRROR_ROT270
		return y, x
	case 5: // TRANS_ROT90
		return y, height - 1 - x
	case 6: // TRANS_ROT270
		return width - 1 - y, x
	case 7: // TRANS_MIRROR_ROT90
		return width - 1 - y, height - 1 - x
	default:
		return x, y
	}
}
