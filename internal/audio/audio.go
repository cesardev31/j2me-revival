// Package audio defines the UI-independent audio engine boundary.
package audio

import (
	"context"

	"github.com/j2me-revival/j2me-revival/api"
)

// Engine produces normalized PCM buffers for a host adapter.
type Engine interface {
	Start(context.Context) error
	Pause(context.Context) error
	Reset(context.Context) error
	Buffer(context.Context) (api.AudioBuffer, error)
}
