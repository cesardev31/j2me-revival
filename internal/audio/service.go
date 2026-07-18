package audio

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/j2me-revival/j2me-revival/api"
	"github.com/j2me-revival/j2me-revival/internal/audio/midi"
)

// Sink is the replaceable host boundary for normalized PCM playback.
type Sink interface {
	Play(context.Context, api.AudioBuffer) error
	Stop(context.Context) error
}

// Service decodes Java ME media into canonical PCM before reaching a platform.
type Service struct {
	sink      Sink
	mu        sync.Mutex
	sequence  uint64
	attempts  uint64
	decoded   uint64
	lastError string
}

func NewService(sink Sink) (*Service, error) {
	if sink == nil {
		return nil, fmt.Errorf("audio sink is required")
	}
	return &Service{sink: sink}, nil
}

func (s *Service) Play(ctx context.Context, contentType string, encoded []byte, level int) (time.Duration, error) {
	s.mu.Lock()
	s.attempts++
	s.mu.Unlock()
	var buffer api.AudioBuffer
	var err error
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "audio/midi", "audio/x-midi", "audio/mid":
		buffer, err = midi.Decode(encoded)
	default:
		err = fmt.Errorf("unsupported media type %q", contentType)
	}
	if err != nil {
		s.recordError(err)
		return 0, err
	}
	if level < 0 {
		level = 0
	} else if level > 100 {
		level = 100
	}
	applyLevel(buffer.Samples, level)
	s.mu.Lock()
	s.sequence++
	buffer.Sequence = s.sequence
	s.mu.Unlock()
	if err := s.sink.Play(ctx, buffer); err != nil {
		s.recordError(err)
		return 0, err
	}
	s.mu.Lock()
	s.decoded++
	s.lastError = ""
	s.mu.Unlock()
	bytesPerFrame := buffer.Format.Channels * (buffer.Format.BitDepth / 8)
	if bytesPerFrame <= 0 || buffer.Format.SampleRate <= 0 {
		return 0, fmt.Errorf("decoded audio has an invalid format")
	}
	frames := len(buffer.Samples) / bytesPerFrame
	return time.Duration(frames) * time.Second / time.Duration(buffer.Format.SampleRate), nil
}

func (s *Service) Stop(ctx context.Context) error { return s.sink.Stop(ctx) }

func (s *Service) Stats() (attempts, decoded uint64, lastError string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts, s.decoded, s.lastError
}

func (s *Service) recordError(err error) {
	s.mu.Lock()
	s.lastError = err.Error()
	s.mu.Unlock()
}

func applyLevel(samples []byte, level int) {
	for index := 0; index+1 < len(samples); index += 2 {
		value := int16(uint16(samples[index]) | uint16(samples[index+1])<<8)
		scaled := int16(int32(value) * int32(level) / 100)
		samples[index], samples[index+1] = byte(scaled), byte(uint16(scaled)>>8)
	}
}

// DiscardSink keeps headless probes independent from an audio device.
type DiscardSink struct{}

func (DiscardSink) Play(context.Context, api.AudioBuffer) error { return nil }
func (DiscardSink) Stop(context.Context) error                  { return nil }
