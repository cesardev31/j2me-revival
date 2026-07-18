package classloader

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"testing"

	"github.com/j2me-revival/j2me-revival/api"
)

func TestArchiveLoaderCachesParsedClass(t *testing.T) {
	archive := &fakeArchive{class: minimalClass(t)}
	loader := NewArchiveLoader(archive, bytes.NewReader([]byte{1}), 1)

	first, err := loader.Load(context.Background(), "Test")
	if err != nil {
		t.Fatalf("first Load returned an error: %v", err)
	}
	second, err := loader.Load(context.Background(), "Test")
	if err != nil {
		t.Fatalf("second Load returned an error: %v", err)
	}
	if first != second {
		t.Fatal("cached load returned a different class instance")
	}
	if archive.opens != 1 {
		t.Fatalf("archive opened %d times, want 1", archive.opens)
	}
}

type fakeArchive struct {
	class []byte
	opens int
}

func (*fakeArchive) Inspect(context.Context, io.ReaderAt, int64) (api.GameMetadata, error) {
	return api.GameMetadata{}, nil
}

func (*fakeArchive) OpenIcon(context.Context, io.ReaderAt, int64, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(nil)), nil
}

func (f *fakeArchive) OpenClass(context.Context, io.ReaderAt, int64, string) (io.ReadCloser, error) {
	f.opens++
	return io.NopCloser(bytes.NewReader(f.class)), nil
}

func (f *fakeArchive) OpenResource(context.Context, io.ReaderAt, int64, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(nil)), nil
}

func (*fakeArchive) ClassNames(context.Context, io.ReaderAt, int64) ([]string, error) {
	return []string{"Test"}, nil
}

func minimalClass(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	write := func(value any) {
		t.Helper()
		if err := binary.Write(&output, binary.BigEndian, value); err != nil {
			t.Fatalf("write class fixture: %v", err)
		}
	}
	utf8Entry := func(value string) {
		write(uint8(1))
		write(uint16(len(value)))
		output.WriteString(value)
	}

	write(uint32(0xcafebabe))
	write(uint16(3))
	write(uint16(45))
	write(uint16(8))
	utf8Entry("Test")
	write(uint8(7))
	write(uint16(1))
	utf8Entry("java/lang/Object")
	write(uint8(7))
	write(uint16(3))
	utf8Entry("<init>")
	utf8Entry("()V")
	utf8Entry("Code")
	write(uint16(0x0021))
	write(uint16(2))
	write(uint16(4))
	write(uint16(0))
	write(uint16(0))
	write(uint16(1))
	write(uint16(0x0001))
	write(uint16(5))
	write(uint16(6))
	write(uint16(1))
	write(uint16(7))
	write(uint32(13))
	write(uint16(1))
	write(uint16(1))
	write(uint32(1))
	write(uint8(0xb1))
	write(uint16(0))
	write(uint16(0))
	write(uint16(0))
	return output.Bytes()
}
