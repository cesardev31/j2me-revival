// Package renderer converts framebuffer content into a canonical RGBA frame.
package renderer

import (
	"context"

	"github.com/j2me-revival/j2me-revival/api"
	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
)

// Renderer is one stage of the UI-independent graphics pipeline.
type Renderer interface {
	Render(context.Context, framebuffer.Surface) (api.Frame, error)
}
