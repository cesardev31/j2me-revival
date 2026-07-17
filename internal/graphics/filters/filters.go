// Package filters defines composable post-processing stages.
package filters

import (
	"context"

	"github.com/j2me-revival/j2me-revival/api"
)

// Filter transforms a frame while preserving ownership isolation.
type Filter interface {
	Name() string
	Apply(context.Context, api.Frame) (api.Frame, error)
}
