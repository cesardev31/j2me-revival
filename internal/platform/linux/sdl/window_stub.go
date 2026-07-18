//go:build !linux || !cgo

package sdl

import (
	"fmt"

	"github.com/j2me-revival/j2me-revival/api"
)

type Window struct{}
type KeyTransition struct {
	Key     api.VirtualKey
	Pressed bool
}

func New(string, int, int, int) (*Window, error) {
	return nil, fmt.Errorf("SDL2 preview requires Linux with cgo enabled")
}

func (*Window) Present(api.Frame) error            { return fmt.Errorf("SDL2 preview is unavailable") }
func (*Window) Poll() bool                         { return false }
func (*Window) PollInput() (bool, []KeyTransition) { return false, nil }
func (*Window) Close()                             {}
