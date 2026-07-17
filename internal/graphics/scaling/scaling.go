// Package scaling defines replaceable frame scaling algorithms.
package scaling

import (
	"context"

	"github.com/j2me-revival/j2me-revival/api"
)

// Algorithm identifies a configured scaler without coupling callers to a type.
type Algorithm string

const (
	AlgorithmNearestNeighbor Algorithm = "nearest_neighbor"
)

// Scaler resizes a frame. Future implementations may provide bilinear, EPX,
// ScaleNx, HQNx, xBR, xBRZ, scanline, CRT, and LCD algorithms.
type Scaler interface {
	Algorithm() Algorithm
	Scale(context.Context, api.Frame, int, int) (api.Frame, error)
}
