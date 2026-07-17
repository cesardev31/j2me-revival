// Package savestate defines versioned emulator state serialization.
package savestate

import "io"

// Codec serializes state without owning its storage destination.
type Codec interface {
	Encode(io.Writer) error
	Decode(io.Reader) error
	Version() uint32
}
