// Package jar defines inspection of user-supplied Java archives.
package jar

import (
	"context"
	"io"

	"github.com/j2me-revival/j2me-revival/api"
)

// Reader will inspect ZIP entries, manifests, icons, and metadata without
// executing archive content.
type Reader interface {
	Inspect(context.Context, io.ReaderAt, int64) (api.GameMetadata, error)
	OpenIcon(context.Context, io.ReaderAt, int64, string) (io.ReadCloser, error)
	OpenClass(context.Context, io.ReaderAt, int64, string) (io.ReadCloser, error)
	OpenResource(context.Context, io.ReaderAt, int64, string) (io.ReadCloser, error)
	ClassNames(context.Context, io.ReaderAt, int64) ([]string, error)
}

// Limits bounds work performed while inspecting untrusted user archives.
type Limits struct {
	MaxArchiveSize  int64
	MaxEntries      int
	MaxManifestSize int64
	MaxIconSize     int64
	MaxClassSize    int64
	MaxResourceSize int64
}

// DefaultLimits returns conservative limits that comfortably fit typical
// Java ME packages while preventing unbounded allocation during inspection.
func DefaultLimits() Limits {
	return Limits{
		MaxArchiveSize:  64 << 20,
		MaxEntries:      4096,
		MaxManifestSize: 1 << 20,
		MaxIconSize:     8 << 20,
		MaxClassSize:    8 << 20,
		MaxResourceSize: 32 << 20,
	}
}
