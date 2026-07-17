// Package classloader defines class lookup and loading boundaries.
package classloader

import "context"

// Class is the minimal opaque class representation for this architecture phase.
type Class struct{ Name string }

// Loader resolves classes without dictating their backing storage.
type Loader interface {
	Load(context.Context, string) (Class, error)
}
