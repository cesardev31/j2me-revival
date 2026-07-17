// Package storage defines persistence independent of platform filesystems.
package storage

import (
	"context"
	"io"
)

// Store provides namespaced binary persistence for engine services.
type Store interface {
	Open(context.Context, string) (io.ReadCloser, error)
	Create(context.Context, string) (io.WriteCloser, error)
	Delete(context.Context, string) error
	Exists(context.Context, string) (bool, error)
}
