// Package jad defines parsing for optional Java Application Descriptor files.
package jad

import (
	"io"

	"github.com/j2me-revival/j2me-revival/api"
)

// Parser normalizes JAD attributes into shared game metadata.
type Parser interface {
	Parse(io.Reader) (api.GameMetadata, error)
}
