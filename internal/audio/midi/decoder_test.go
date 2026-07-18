package midi

import "testing"

func TestDecodeRendersNoteToStereoPCM(t *testing.T) {
	contents := []byte{
		'M', 'T', 'h', 'd', 0, 0, 0, 6, 0, 0, 0, 1, 0, 96,
		'M', 'T', 'r', 'k', 0, 0, 0, 12,
		0, 0x90, 69, 127,
		96, 0x80, 69, 0,
		0, 0xff, 0x2f, 0,
	}
	buffer, err := Decode(contents)
	if err != nil {
		t.Fatal(err)
	}
	if buffer.Format.SampleRate != 44100 || buffer.Format.Channels != 2 || buffer.Format.BitDepth != 16 || len(buffer.Samples) == 0 {
		t.Fatalf("unexpected audio buffer: %+v bytes=%d", buffer.Format, len(buffer.Samples))
	}
	nonZero := false
	for _, sample := range buffer.Samples {
		if sample != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatal("rendered PCM is silent")
	}
}
