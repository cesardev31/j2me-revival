package main

import (
	"testing"

	"github.com/j2me-revival/j2me-revival/api"
)

func TestDiagnosticFrameMatchesPublicRGBAContract(t *testing.T) {
	frame := diagnosticFrame(7)
	if frame.Width != frameWidth || frame.Height != frameHeight || frame.Stride != frameWidth*4 {
		t.Fatalf("unexpected frame geometry: %+v", frame)
	}
	if frame.Format != api.PixelFormatRGBA8888 || len(frame.Pixels) != frame.Stride*frame.Height {
		t.Fatalf("invalid RGBA frame: format=%d bytes=%d", frame.Format, len(frame.Pixels))
	}
}
