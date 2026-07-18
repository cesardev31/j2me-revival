package jar

import (
	"context"
	"io"
)

// ResourceProvider adapts one open JAR to the engine resource boundary. It does
// not own source; callers must keep it open for the provider's lifetime.
type ResourceProvider struct {
	inspector *Inspector
	source    io.ReaderAt
	size      int64
}

func NewResourceProvider(inspector *Inspector, source io.ReaderAt, size int64) *ResourceProvider {
	return &ResourceProvider{inspector: inspector, source: source, size: size}
}

func (p *ResourceProvider) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	if p == nil || p.inspector == nil || p.source == nil {
		return nil, io.ErrUnexpectedEOF
	}
	return p.inspector.OpenResource(ctx, p.source, p.size, name)
}
