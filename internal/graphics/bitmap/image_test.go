package bitmap

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestFromARGBConvertsToRGBA(t *testing.T) {
	image, err := FromARGB([]int32{-2143281136, -16711165}, 2, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x40, 0x20, 0x10, 0x80, 0x01, 0x02, 0x03, 0xff}
	if got := image.Pixels(); !bytes.Equal(got, want) {
		t.Fatalf("pixels = %x, want %x", got, want)
	}
}

func TestDecodePNG(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	source.SetNRGBA(0, 0, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if got := decoded.Pixels(); !bytes.Equal(got, []byte{12, 34, 56, 255}) {
		t.Fatalf("decoded pixels = %v", got)
	}
}

func TestFromARGBForcesOpaqueWhenAlphaIsDisabled(t *testing.T) {
	image, err := FromARGB([]int32{0x00112233}, 1, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := image.Pixels()[3]; got != 0xff {
		t.Fatalf("alpha = %x, want ff", got)
	}
}

func TestRegionRotatesClockwise(t *testing.T) {
	image, _ := FromARGB([]int32{0xff0000, 0x00ff00}, 1, 2, false)
	rotated, err := image.Region(0, 0, 1, 2, 5)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Width() != 2 || rotated.Height() != 1 {
		t.Fatalf("rotated dimensions = %dx%d", rotated.Width(), rotated.Height())
	}
	pixels := rotated.Pixels()
	if pixels[1] != 0xff || pixels[4] != 0xff {
		t.Fatalf("rotated pixels = %x", pixels)
	}
}
