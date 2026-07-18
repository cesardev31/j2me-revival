package audio

import (
	"context"
	"testing"
	"time"

	"github.com/j2me-revival/j2me-revival/api"
)

type recordingSink struct{ buffer api.AudioBuffer }

func (s *recordingSink) Play(_ context.Context, buffer api.AudioBuffer) error {
	s.buffer = buffer
	return nil
}
func (*recordingSink) Stop(context.Context) error { return nil }

func TestServiceReportsDecodedPlaybackDuration(t *testing.T) {
	contents := []byte{
		'M', 'T', 'h', 'd', 0, 0, 0, 6, 0, 0, 0, 1, 0, 96,
		'M', 'T', 'r', 'k', 0, 0, 0, 12,
		0, 0x90, 69, 127,
		96, 0x80, 69, 0,
		0, 0xff, 0x2f, 0,
	}
	sink := &recordingSink{}
	service, _ := NewService(sink)
	duration, err := service.Play(context.Background(), "audio/midi", contents, 100)
	if err != nil {
		t.Fatal(err)
	}
	expectedFrames := len(sink.buffer.Samples) / 4
	expected := time.Duration(expectedFrames) * time.Second / 44100
	if duration != expected || duration <= 0 {
		t.Fatalf("duration = %v; want %v", duration, expected)
	}
}
