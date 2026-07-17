// Package resources defines read-only access to bundled engine resources.
package resources

import (
	"context"
	"io"
)

// Provider resolves engine resources without assuming a host filesystem.
type Provider interface {
	Open(context.Context, string) (io.ReadCloser, error)
}
