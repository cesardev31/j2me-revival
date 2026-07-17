// Package graphics defines composition boundaries for the frame pipeline.
package graphics

import (
	"context"

	"github.com/j2me-revival/j2me-revival/api"
)

// Pipeline transforms the emulated framebuffer into an RGBA frame ready for a
// frontend. Implementations will compose renderer, filters, and scaler stages.
type Pipeline interface {
	Frame(context.Context) (api.Frame, error)
}
