// Package midi decodes Standard MIDI Files into deterministic PCM without a
// host synthesizer dependency.
package midi

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"

	"github.com/j2me-revival/j2me-revival/api"
)

const (
	sampleRate       = 44100
	channels         = 2
	maxDuration      = 5 * 60 * sampleRate
	defaultTempoUSec = 500000
)

type eventKind uint8

const (
	noteOff eventKind = iota
	noteOn
	tempoChange
)

type event struct {
	tick     uint64
	order    uint64
	kind     eventKind
	channel  byte
	note     byte
	velocity byte
	tempo    uint32
}

type voice struct {
	phase     float64
	step      float64
	amplitude float64
}

// Decode renders MIDI note events with a small sine-wave synthesizer. Program,
// controller and percussion timbres are intentionally deferred.
func Decode(contents []byte) (api.AudioBuffer, error) {
	division, events, err := parse(contents)
	if err != nil {
		return api.AudioBuffer{}, err
	}
	if division == 0 || division&0x8000 != 0 {
		return api.AudioBuffer{}, fmt.Errorf("SMPTE MIDI timing is not supported")
	}
	sort.SliceStable(events, func(left, right int) bool {
		if events[left].tick == events[right].tick {
			return events[left].order < events[right].order
		}
		return events[left].tick < events[right].tick
	})
	tempo := uint64(defaultTempoUSec)
	lastTick, samplePosition := uint64(0), 0
	voices := make(map[uint16]*voice)
	samples := make([]byte, 0)
	for _, current := range events {
		deltaTicks := current.tick - lastTick
		interval := int(deltaTicks * tempo * sampleRate / (uint64(division) * 1_000_000))
		if samplePosition+interval > maxDuration {
			return api.AudioBuffer{}, fmt.Errorf("MIDI exceeds five minute safety limit")
		}
		samples = render(samples, voices, interval)
		samplePosition += interval
		lastTick = current.tick
		switch current.kind {
		case tempoChange:
			if current.tempo != 0 {
				tempo = uint64(current.tempo)
			}
		case noteOn:
			key := uint16(current.channel)<<8 | uint16(current.note)
			frequency := 440 * math.Pow(2, (float64(current.note)-69)/12)
			voices[key] = &voice{step: 2 * math.Pi * frequency / sampleRate, amplitude: float64(current.velocity) / 127}
		case noteOff:
			delete(voices, uint16(current.channel)<<8|uint16(current.note))
		}
	}
	// A short tail makes the last note audible when a file omits its note-off.
	samples = render(samples, voices, sampleRate/20)
	return api.AudioBuffer{Format: api.AudioFormat{SampleRate: sampleRate, Channels: channels, BitDepth: 16}, Samples: samples}, nil
}

func render(destination []byte, voices map[uint16]*voice, count int) []byte {
	for range count {
		mixed := 0.0
		for _, voice := range voices {
			mixed += math.Sin(voice.phase) * voice.amplitude
			voice.phase += voice.step
			if voice.phase >= 2*math.Pi {
				voice.phase -= 2 * math.Pi
			}
		}
		if len(voices) > 0 {
			mixed /= math.Sqrt(float64(len(voices)))
		}
		mixed = math.Max(-1, math.Min(1, mixed*0.22))
		value := int16(mixed * math.MaxInt16)
		for range channels {
			destination = binary.LittleEndian.AppendUint16(destination, uint16(value))
		}
	}
	return destination
}

func parse(contents []byte) (uint16, []event, error) {
	if len(contents) < 14 || string(contents[:4]) != "MThd" || binary.BigEndian.Uint32(contents[4:8]) < 6 {
		return 0, nil, fmt.Errorf("invalid MIDI header")
	}
	tracks := int(binary.BigEndian.Uint16(contents[10:12]))
	division := binary.BigEndian.Uint16(contents[12:14])
	offset := 8 + int(binary.BigEndian.Uint32(contents[4:8]))
	all := make([]event, 0)
	order := uint64(0)
	for track := 0; track < tracks; track++ {
		if offset+8 > len(contents) || string(contents[offset:offset+4]) != "MTrk" {
			return 0, nil, fmt.Errorf("missing MIDI track %d", track)
		}
		length := int(binary.BigEndian.Uint32(contents[offset+4 : offset+8]))
		offset += 8
		if length < 0 || offset+length > len(contents) {
			return 0, nil, fmt.Errorf("truncated MIDI track %d", track)
		}
		events, err := parseTrack(contents[offset:offset+length], &order)
		if err != nil {
			return 0, nil, fmt.Errorf("track %d: %w", track, err)
		}
		all = append(all, events...)
		offset += length
	}
	return division, all, nil
}

func parseTrack(track []byte, order *uint64) ([]event, error) {
	position := 0
	tick := uint64(0)
	running := byte(0)
	events := make([]event, 0)
	for position < len(track) {
		delta, next, err := variableLength(track, position)
		if err != nil {
			return nil, err
		}
		position = next
		tick += uint64(delta)
		if position >= len(track) {
			return nil, fmt.Errorf("missing event status")
		}
		status := track[position]
		if status&0x80 != 0 {
			position++
			if status < 0xf0 {
				running = status
			}
		} else if running != 0 {
			status = running
		} else {
			return nil, fmt.Errorf("invalid running status")
		}
		if status == 0xff {
			if position >= len(track) {
				return nil, fmt.Errorf("truncated meta event")
			}
			typeByte := track[position]
			position++
			length, afterLength, err := variableLength(track, position)
			if err != nil || afterLength+int(length) > len(track) {
				return nil, fmt.Errorf("truncated meta payload")
			}
			position = afterLength
			if typeByte == 0x51 && length == 3 {
				tempo := uint32(track[position])<<16 | uint32(track[position+1])<<8 | uint32(track[position+2])
				events = append(events, event{tick: tick, order: *order, kind: tempoChange, tempo: tempo})
				*order++
			}
			position += int(length)
			continue
		}
		if status == 0xf0 || status == 0xf7 {
			length, afterLength, err := variableLength(track, position)
			if err != nil || afterLength+int(length) > len(track) {
				return nil, fmt.Errorf("truncated system event")
			}
			position = afterLength + int(length)
			continue
		}
		kind := status & 0xf0
		dataLength := 2
		if kind == 0xc0 || kind == 0xd0 {
			dataLength = 1
		}
		if position+dataLength > len(track) {
			return nil, fmt.Errorf("truncated channel event")
		}
		first := track[position]
		second := byte(0)
		if dataLength == 2 {
			second = track[position+1]
		}
		position += dataLength
		if kind == 0x90 && second != 0 {
			events = append(events, event{tick: tick, order: *order, kind: noteOn, channel: status & 0x0f, note: first, velocity: second})
			*order++
		} else if kind == 0x80 || kind == 0x90 {
			events = append(events, event{tick: tick, order: *order, kind: noteOff, channel: status & 0x0f, note: first})
			*order++
		}
	}
	return events, nil
}

func variableLength(contents []byte, position int) (uint32, int, error) {
	value := uint32(0)
	for count := 0; count < 4; count++ {
		if position >= len(contents) {
			return 0, position, fmt.Errorf("truncated variable length value")
		}
		current := contents[position]
		position++
		value = value<<7 | uint32(current&0x7f)
		if current&0x80 == 0 {
			return value, position, nil
		}
	}
	return 0, position, fmt.Errorf("variable length value exceeds four bytes")
}
