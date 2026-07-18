// Package rms implements the persistent record model used by Java ME RMS.
package rms

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"sort"
	"sync"

	"github.com/j2me-revival/j2me-revival/internal/storage"
)

const (
	formatMagic     = "J2RMS001"
	maxDatabaseSize = 64 << 20
	maxRecordSize   = 16 << 20
)

// StoreNotFoundError reports an attempt to open a store that does not exist.
type StoreNotFoundError struct{ Name string }

func (e *StoreNotFoundError) Error() string { return "record store " + e.Name + " not found" }

// RecordNotFoundError reports an unknown record ID in an open store.
type RecordNotFoundError struct{ ID int32 }

func (e *RecordNotFoundError) Error() string { return fmt.Sprintf("record %d not found", e.ID) }

// NotOpenError reports access to a store that has not been opened by the service.
type NotOpenError struct{ Name string }

func (e *NotOpenError) Error() string { return fmt.Sprintf("record store %q is not open", e.Name) }

type recordStore struct {
	nextID  uint32
	records map[uint32][]byte
}

// Service isolates record stores by MIDlet suite and persists mutations through
// the generic storage boundary.
type Service struct {
	storage   storage.Store
	namespace string

	mu     sync.Mutex
	loaded map[string]*recordStore
}

func New(storageBackend storage.Store, suiteID string) (*Service, error) {
	if storageBackend == nil || suiteID == "" {
		return nil, fmt.Errorf("storage backend and suite ID are required")
	}
	return &Service{storage: storageBackend, namespace: base64.RawURLEncoding.EncodeToString([]byte(suiteID)), loaded: make(map[string]*recordStore)}, nil
}

func (s *Service) Open(ctx context.Context, name string, create bool) error {
	if err := validateName(name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.loaded[name]; found {
		return nil
	}
	key := s.key(name)
	exists, err := s.storage.Exists(ctx, key)
	if err != nil {
		return err
	}
	if !exists {
		if !create {
			return &StoreNotFoundError{Name: name}
		}
		store := &recordStore{nextID: 1, records: make(map[uint32][]byte)}
		s.loaded[name] = store
		return s.persistLocked(ctx, name, store)
	}
	reader, err := s.storage.Open(ctx, key)
	if err != nil {
		return err
	}
	defer reader.Close()
	contents, err := io.ReadAll(io.LimitReader(reader, maxDatabaseSize+1))
	if err != nil {
		return err
	}
	if len(contents) > maxDatabaseSize {
		return fmt.Errorf("record store %q exceeds safety limit", name)
	}
	store, err := decode(contents)
	if err != nil {
		return fmt.Errorf("decode record store %q: %w", name, err)
	}
	s.loaded[name] = store
	return nil
}

func (s *Service) Add(ctx context.Context, name string, data []byte) (int32, error) {
	if len(data) > maxRecordSize {
		return 0, fmt.Errorf("record exceeds %d bytes", maxRecordSize)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	store, err := s.openedLocked(name)
	if err != nil {
		return 0, err
	}
	if store.nextID == 0 || store.nextID > uint32(^uint32(0)>>1) {
		return 0, fmt.Errorf("record ID space exhausted")
	}
	id := store.nextID
	store.nextID++
	store.records[id] = append([]byte(nil), data...)
	if err := s.persistLocked(ctx, name, store); err != nil {
		delete(store.records, id)
		store.nextID = id
		return 0, err
	}
	return int32(id), nil
}

func (s *Service) Set(ctx context.Context, name string, id int32, data []byte) error {
	if id <= 0 || len(data) > maxRecordSize {
		return fmt.Errorf("invalid record ID or size")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	store, err := s.openedLocked(name)
	if err != nil {
		return err
	}
	previous, found := store.records[uint32(id)]
	if !found {
		return &RecordNotFoundError{ID: id}
	}
	store.records[uint32(id)] = append([]byte(nil), data...)
	if err := s.persistLocked(ctx, name, store); err != nil {
		store.records[uint32(id)] = previous
		return err
	}
	return nil
}

func (s *Service) Get(name string, id int32) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	store, err := s.openedLocked(name)
	if err != nil {
		return nil, err
	}
	data, found := store.records[uint32(id)]
	if !found || id <= 0 {
		return nil, &RecordNotFoundError{ID: id}
	}
	return append([]byte(nil), data...), nil
}

func (s *Service) Count(name string) (int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	store, err := s.openedLocked(name)
	if err != nil {
		return 0, err
	}
	return int32(len(store.records)), nil
}

func (s *Service) Close(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.openedLocked(name)
	return err
}

func (s *Service) openedLocked(name string) (*recordStore, error) {
	store := s.loaded[name]
	if store == nil {
		return nil, &NotOpenError{Name: name}
	}
	return store, nil
}

func (s *Service) persistLocked(ctx context.Context, name string, store *recordStore) error {
	contents, err := encode(store)
	if err != nil {
		return err
	}
	writer, err := s.storage.Create(ctx, s.key(name))
	if err != nil {
		return err
	}
	_, err = writer.Write(contents)
	closeErr := writer.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (s *Service) key(name string) string {
	encodedName := base64.RawURLEncoding.EncodeToString([]byte(name))
	return "rms/" + s.namespace + "/" + encodedName
}

func validateName(name string) error {
	if name == "" || len(name) > 128 {
		return fmt.Errorf("record store name must contain 1..128 bytes")
	}
	return nil
}

func encode(store *recordStore) ([]byte, error) {
	ids := make([]int, 0, len(store.records))
	for id := range store.records {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	size := len(formatMagic) + 8
	for _, id := range ids {
		size += 8 + len(store.records[uint32(id)])
	}
	if size > maxDatabaseSize {
		return nil, fmt.Errorf("record store exceeds %d bytes", maxDatabaseSize)
	}
	contents := make([]byte, size)
	copy(contents, formatMagic)
	binary.BigEndian.PutUint32(contents[8:12], store.nextID)
	binary.BigEndian.PutUint32(contents[12:16], uint32(len(ids)))
	offset := 16
	for _, rawID := range ids {
		id := uint32(rawID)
		data := store.records[id]
		binary.BigEndian.PutUint32(contents[offset:offset+4], id)
		binary.BigEndian.PutUint32(contents[offset+4:offset+8], uint32(len(data)))
		copy(contents[offset+8:], data)
		offset += 8 + len(data)
	}
	return contents, nil
}

func decode(contents []byte) (*recordStore, error) {
	if len(contents) < 16 || string(contents[:8]) != formatMagic {
		return nil, fmt.Errorf("invalid RMS header")
	}
	nextID := binary.BigEndian.Uint32(contents[8:12])
	count := binary.BigEndian.Uint32(contents[12:16])
	if nextID == 0 || uint64(count) > uint64(len(contents))/8 {
		return nil, fmt.Errorf("invalid RMS counters")
	}
	store := &recordStore{nextID: nextID, records: make(map[uint32][]byte, count)}
	offset := 16
	for record := uint32(0); record < count; record++ {
		if offset+8 > len(contents) {
			return nil, fmt.Errorf("truncated record header")
		}
		id := binary.BigEndian.Uint32(contents[offset : offset+4])
		length := binary.BigEndian.Uint32(contents[offset+4 : offset+8])
		offset += 8
		if id == 0 || uint64(length) > uint64(len(contents)-offset) {
			return nil, fmt.Errorf("invalid record %d", id)
		}
		if _, duplicate := store.records[id]; duplicate {
			return nil, fmt.Errorf("duplicate record %d", id)
		}
		store.records[id] = append([]byte(nil), contents[offset:offset+int(length)]...)
		offset += int(length)
	}
	if offset != len(contents) {
		return nil, fmt.Errorf("RMS file has trailing bytes")
	}
	return store, nil
}
