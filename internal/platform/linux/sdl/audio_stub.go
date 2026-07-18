//go:build !linux || !cgo

package sdl

import (
	"context"
	"fmt"

	"github.com/j2me-revival/j2me-revival/api"
)

type AudioSink struct{}

func NewAudioSink() (*AudioSink, error) {
	return nil, fmt.Errorf("SDL audio requires Linux with cgo enabled")
}
func (*AudioSink) Play(context.Context, api.AudioBuffer) error {
	return fmt.Errorf("SDL audio is unavailable")
}
func (*AudioSink) Stop(context.Context) error { return nil }
func (*AudioSink) Close()                     {}
func (*AudioSink) Stats() (uint64, uint64)    { return 0, 0 }
