// Package memory provides a deterministic in-memory storage adapter for tests
// and ephemeral emulator sessions.
package memory

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"sync"
)

// Store implements storage.Store without filesystem or platform dependencies.
type Store struct {
	mu    sync.RWMutex
	files map[string][]byte
}

func New() *Store { return &Store{files: make(map[string][]byte)} }

func (s *Store) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	contents, found := s.files[name]
	copyOfContents := append([]byte(nil), contents...)
	s.mu.RUnlock()
	if !found {
		return nil, fmt.Errorf("open %q: %w", name, fs.ErrNotExist)
	}
	return io.NopCloser(bytes.NewReader(copyOfContents)), nil
}

func (s *Store) Create(ctx context.Context, name string) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("storage name is required")
	}
	return &writer{store: s, name: name}, nil
}

func (s *Store) Delete(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.files[name]; !found {
		return fmt.Errorf("delete %q: %w", name, fs.ErrNotExist)
	}
	delete(s.files, name)
	return nil
}

func (s *Store) Exists(ctx context.Context, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, found := s.files[name]
	return found, nil
}

type writer struct {
	store  *Store
	name   string
	buffer bytes.Buffer
	closed bool
}

func (w *writer) Write(data []byte) (int, error) {
	if w.closed {
		return 0, fmt.Errorf("writer is closed")
	}
	return w.buffer.Write(data)
}

func (w *writer) Close() error {
	if w.closed {
		return fmt.Errorf("writer is already closed")
	}
	w.closed = true
	w.store.mu.Lock()
	w.store.files[w.name] = append([]byte(nil), w.buffer.Bytes()...)
	w.store.mu.Unlock()
	return nil
}
