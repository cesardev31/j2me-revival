// Package framebuffer defines the pixel surface written by Java ME graphics APIs.
package framebuffer

import "github.com/j2me-revival/j2me-revival/api"

// Surface is the graphics pipeline's source and does not expose host rendering.
type Surface interface {
	Dimensions() (width, height int)
	Snapshot() (api.Frame, error)
	Clear() error
}
