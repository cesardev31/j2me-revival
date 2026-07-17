// Package input maps host events to the virtual Java ME keypad.
package input

import (
	"context"

	"github.com/j2me-revival/j2me-revival/api"
)

// Sink receives normalized keys and knows nothing about keyboards, touchscreens,
// or gamepads.
type Sink interface {
	Press(context.Context, api.VirtualKey) error
	Release(context.Context, api.VirtualKey) error
}

// Mapping translates a platform control identifier into a virtual key.
type Mapping interface {
	VirtualKey(control string) (api.VirtualKey, bool)
}
