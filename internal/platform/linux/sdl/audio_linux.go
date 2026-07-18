//go:build linux && cgo

package sdl

/*
#cgo pkg-config: sdl2
#include <SDL2/SDL.h>

static SDL_AudioDeviceID j2me_open_audio(void) {
    SDL_AudioSpec desired;
    SDL_zero(desired);
    desired.freq = 44100;
    desired.format = AUDIO_S16SYS;
    desired.channels = 2;
    desired.samples = 1024;
    desired.callback = NULL;
    return SDL_OpenAudioDevice(NULL, 0, &desired, NULL, 0);
}
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"unsafe"

	"github.com/j2me-revival/j2me-revival/api"
)

// AudioSink queues canonical engine PCM to the Linux audio device.
type AudioSink struct {
	mu     sync.Mutex
	device C.SDL_AudioDeviceID
	played uint64
	bytes  uint64
}

func NewAudioSink() (*AudioSink, error) {
	if C.SDL_InitSubSystem(C.SDL_INIT_AUDIO) != 0 {
		return nil, sdlError("initialize SDL audio")
	}
	device := C.j2me_open_audio()
	if device == 0 {
		C.SDL_QuitSubSystem(C.SDL_INIT_AUDIO)
		return nil, sdlError("open audio device")
	}
	return &AudioSink{device: device}, nil
}

func (s *AudioSink) Play(ctx context.Context, buffer api.AudioBuffer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if buffer.Format.SampleRate != 44100 || buffer.Format.Channels != 2 || buffer.Format.BitDepth != 16 || len(buffer.Samples) == 0 {
		return fmt.Errorf("SDL audio requires non-empty 44100 Hz stereo S16 PCM")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	C.SDL_ClearQueuedAudio(s.device)
	if C.SDL_QueueAudio(s.device, unsafe.Pointer(&buffer.Samples[0]), C.Uint32(len(buffer.Samples))) != 0 {
		return sdlError("queue audio")
	}
	s.played++
	s.bytes += uint64(len(buffer.Samples))
	C.SDL_PauseAudioDevice(s.device, 0)
	return nil
}

func (s *AudioSink) Stats() (buffers, bytes uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.played, s.bytes
}

func (s *AudioSink) Stop(context.Context) error {
	s.mu.Lock()
	C.SDL_ClearQueuedAudio(s.device)
	C.SDL_PauseAudioDevice(s.device, 1)
	s.mu.Unlock()
	return nil
}

func (s *AudioSink) Close() {
	s.mu.Lock()
	if s.device != 0 {
		C.SDL_CloseAudioDevice(s.device)
		s.device = 0
	}
	s.mu.Unlock()
	C.SDL_QuitSubSystem(C.SDL_INIT_AUDIO)
}
