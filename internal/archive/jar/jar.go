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
}
