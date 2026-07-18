// Package filesystem persists engine data beneath one explicitly selected root.
package filesystem

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Store implements storage.Store with atomic replacement on Close.
type Store struct {
	root string
	mu   sync.RWMutex
}

func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("filesystem storage root is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	return &Store{root: absolute}, nil
}

func (s *Store) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := s.path(name)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	file, err := os.Open(path)
	s.mu.RUnlock()
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", name, err)
	}
	return file, nil
}

func (s *Store) Create(ctx context.Context, name string) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := s.path(name)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".j2me-revival-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary storage file: %w", err)
	}
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporary.Name())
		return nil, err
	}
	return &atomicWriter{store: s, file: temporary, finalPath: path}, nil
}

func (s *Store) Delete(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.path(name)
	if err != nil {
		return err
	}
	s.mu.Lock()
	err = os.Remove(path)
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("delete %q: %w", name, err)
	}
	return nil
}

func (s *Store) Exists(ctx context.Context, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	path, err := s.path(name)
	if err != nil {
		return false, err
	}
	s.mu.RLock()
	_, err = os.Stat(path)
	s.mu.RUnlock()
	if err == nil {
		return true, nil
	}
	if errorsIsNotExist(err) {
		return false, nil
	}
	return false, fmt.Errorf("stat %q: %w", name, err)
}

func errorsIsNotExist(err error) bool {
	return err != nil && (os.IsNotExist(err) || err == fs.ErrNotExist)
}

func (s *Store) path(name string) (string, error) {
	clean := filepath.Clean(name)
	if name == "" || filepath.IsAbs(name) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid storage name %q", name)
	}
	return filepath.Join(s.root, clean), nil
}

type atomicWriter struct {
	store     *Store
	file      *os.File
	finalPath string
	closed    bool
}

func (w *atomicWriter) Write(data []byte) (int, error) {
	if w.closed {
		return 0, fmt.Errorf("writer is closed")
	}
	return w.file.Write(data)
}

func (w *atomicWriter) Close() error {
	if w.closed {
		return fmt.Errorf("writer is already closed")
	}
	w.closed = true
	temporaryPath := w.file.Name()
	if err := w.file.Sync(); err != nil {
		_ = w.file.Close()
		_ = os.Remove(temporaryPath)
		return err
	}
	if err := w.file.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		return err
	}
	w.store.mu.Lock()
	err := os.Rename(temporaryPath, w.finalPath)
	w.store.mu.Unlock()
	if err != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("commit storage file: %w", err)
	}
	return nil
}
