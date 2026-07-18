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
