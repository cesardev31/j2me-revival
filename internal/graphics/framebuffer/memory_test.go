package framebuffer

import "testing"

func TestBufferFillRectHonorsClip(t *testing.T) {
	buffer, _ := New(3, 2)
	buffer.FillRect(0, 0, 3, 2, 0x112233, Rect{1, 0, 1, 2})
	frame, _ := buffer.Snapshot()
	if frame.Pixels[4] != 0x11 || frame.Pixels[5] != 0x22 || frame.Pixels[6] != 0x33 || frame.Pixels[0] != 0 {
		t.Fatalf("unexpected clipped pixels: %x", frame.Pixels)
	}
}

func TestBufferFillArcRespectsSweep(t *testing.T) {
	buffer, err := New(9, 9)
	if err != nil {
		t.Fatal(err)
	}
	buffer.FillArc(0, 0, 9, 9, 0, 90, 0xff0000, Rect{Width: 9, Height: 9})
	frame, err := buffer.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	pixel := func(x, y int) byte { return frame.Pixels[(y*frame.Width+x)*4] }
	if pixel(7, 2) == 0 {
		t.Fatal("positive sweep did not paint the upper-right quadrant")
	}
	if pixel(7, 6) != 0 || pixel(2, 2) != 0 {
		t.Fatal("positive sweep painted outside the upper-right quadrant")
	}
}
