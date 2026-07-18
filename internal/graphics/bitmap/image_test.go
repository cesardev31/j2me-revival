package bitmap

import (
	"bytes"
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

func TestFromARGBForcesOpaqueWhenAlphaIsDisabled(t *testing.T) {
	image, err := FromARGB([]int32{0x00112233}, 1, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := image.Pixels()[3]; got != 0xff {
		t.Fatalf("alpha = %x, want ff", got)
	}
}
