// Package classloader defines class lookup and loading boundaries.
package classloader

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	jararchive "github.com/j2me-revival/j2me-revival/internal/archive/jar"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
)

// Loader resolves classes without dictating their backing storage.
type Loader interface {
	Load(context.Context, string) (*classfile.Class, error)
}

// ArchiveLoader resolves application classes from one user-supplied JAR.
// Parsed classes are immutable and safely shared from its private cache.
type ArchiveLoader struct {
	archive jararchive.Reader
	source  io.ReaderAt
	size    int64

	mu    sync.RWMutex
	cache map[string]*classfile.Class
}

// NewArchiveLoader creates a loader without taking ownership of source.
func NewArchiveLoader(archive jararchive.Reader, source io.ReaderAt, size int64) *ArchiveLoader {
	return &ArchiveLoader{archive: archive, source: source, size: size, cache: make(map[string]*classfile.Class)}
}

// Load parses a class on first use and then returns the immutable cached model.
func (l *ArchiveLoader) Load(ctx context.Context, binaryName string) (*classfile.Class, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(binaryName), ".", "/")
	if normalized == "" {
		return nil, fmt.Errorf("class name is required")
	}
	l.mu.RLock()
	cached := l.cache[normalized]
	l.mu.RUnlock()
	if cached != nil {
		return cached, nil
	}
	if l.archive == nil || l.source == nil || l.size <= 0 {
		return nil, fmt.Errorf("archive loader is not configured")
	}

	reader, err := l.archive.OpenClass(ctx, l.source, l.size, strings.ReplaceAll(normalized, "/", "."))
	if err != nil {
		return nil, fmt.Errorf("open class %s: %w", normalized, err)
	}
	defer reader.Close()
	parsed, err := classfile.Parse(reader)
	if err != nil {
		return nil, fmt.Errorf("parse class %s: %w", normalized, err)
	}
	if parsed.Name != normalized {
		return nil, fmt.Errorf("class entry %s declares itself as %s", normalized, parsed.Name)
	}

	l.mu.Lock()
	if existing := l.cache[normalized]; existing != nil {
		parsed = existing
	} else {
		l.cache[normalized] = parsed
	}
	l.mu.Unlock()
	return parsed, nil
}

var _ Loader = (*ArchiveLoader)(nil)
