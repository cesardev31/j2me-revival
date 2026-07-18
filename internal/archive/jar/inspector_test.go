package jar

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"testing"

	"github.com/j2me-revival/j2me-revival/api"
)

const validManifest = "Manifest-Version: 1.0\r\n" +
	"MIDlet-Name: Synthetic Game\r\n" +
	"MIDlet-Vendor: j2me-revival\r\n" +
	"MIDlet-Version: 1.2.3\r\n" +
	"MIDlet-Icon: /icon.png\r\n" +
	"MIDlet-1: Synthetic Game, /icon.png, example.GameMIDlet\r\n" +
	"MicroEdition-Configuration: CLDC-1.0\r\n" +
	"MicroEdition-Profile: MIDP-2.0\r\n\r\n"

func TestInspectorReadsMIDletMetadata(t *testing.T) {
	archive := buildArchive(t, map[string][]byte{
		manifestPath:               []byte(validManifest),
		"example/GameMIDlet.class": {0xca, 0xfe, 0xba, 0xbe},
		"icon.png":                 {0x89, 'P', 'N', 'G'},
	})

	metadata, err := NewInspector().Inspect(context.Background(), bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatalf("Inspect returned an error: %v", err)
	}
	if metadata.Name != "Synthetic Game" || metadata.MIDletClass != "example.GameMIDlet" {
		t.Fatalf("unexpected metadata: %+v", metadata)
	}
	if metadata.RequiredCLDC != "CLDC-1.0" || metadata.RequiredMIDP != "MIDP-2.0" {
		t.Fatalf("unexpected platform requirements: %+v", metadata)
	}
}

func TestInspectorRejectsMissingMainClass(t *testing.T) {
	archive := buildArchive(t, map[string][]byte{manifestPath: []byte(validManifest)})
	_, err := NewInspector().Inspect(context.Background(), bytes.NewReader(archive), int64(len(archive)))
	if err == nil {
		t.Fatal("expected a missing main class to fail")
	}
	var classified *api.Error
	if !errors.As(err, &classified) || classified.Code != api.ErrorCorruptPackage {
		t.Fatalf("error = %v, want corrupt package classification", err)
	}
}

func TestInspectorOpensNormalizedIconPath(t *testing.T) {
	want := []byte{0x89, 'P', 'N', 'G'}
	archive := buildArchive(t, map[string][]byte{
		manifestPath:               []byte(validManifest),
		"example/GameMIDlet.class": {0xca, 0xfe, 0xba, 0xbe},
		"icon.png":                 want,
	})
	reader, err := NewInspector().OpenIcon(context.Background(), bytes.NewReader(archive), int64(len(archive)), "/icon.png")
	if err != nil {
		t.Fatalf("OpenIcon returned an error: %v", err)
	}
	defer reader.Close()
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read icon: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("icon = %x, want %x", got, want)
	}
}

func TestInspectorRejectsTraversalIconPath(t *testing.T) {
	archive := buildArchive(t, map[string][]byte{
		manifestPath:               []byte(validManifest),
		"example/GameMIDlet.class": {0xca, 0xfe, 0xba, 0xbe},
	})
	_, err := NewInspector().OpenIcon(context.Background(), bytes.NewReader(archive), int64(len(archive)), "../secret")
	if err == nil {
		t.Fatal("expected path traversal to fail")
	}
	var classified *api.Error
	if !errors.As(err, &classified) || classified.Code != api.ErrorInvalidArgument {
		t.Fatalf("error = %v, want invalid argument classification", err)
	}
}

func TestInspectorListsClassesInStableOrder(t *testing.T) {
	archive := buildArchive(t, map[string][]byte{
		manifestPath:               []byte(validManifest),
		"example/GameMIDlet.class": {0xca, 0xfe, 0xba, 0xbe},
		"a/Helper.class":           {0xca, 0xfe, 0xba, 0xbe},
	})
	names, err := NewInspector().ClassNames(context.Background(), bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatalf("ClassNames returned an error: %v", err)
	}
	if len(names) != 2 || names[0] != "a.Helper" || names[1] != "example.GameMIDlet" {
		t.Fatalf("class names = %v, want stable binary-name order", names)
	}
}

func TestInspectorOpensResourceWithoutExtraction(t *testing.T) {
	want := []byte("synthetic resource")
	archive := buildArchive(t, map[string][]byte{
		manifestPath:               []byte(validManifest),
		"example/GameMIDlet.class": {0xca, 0xfe, 0xba, 0xbe},
		"data/game.bin":            want,
	})
	reader, err := NewInspector().OpenResource(context.Background(), bytes.NewReader(archive), int64(len(archive)), "/data/game.bin")
	if err != nil {
		t.Fatalf("OpenResource returned an error: %v", err)
	}
	defer reader.Close()
	got, err := io.ReadAll(reader)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("resource = %q, %v; want %q", got, err, want)
	}
}

func TestInspectorReportsMissingResource(t *testing.T) {
	archive := buildArchive(t, map[string][]byte{
		manifestPath:               []byte(validManifest),
		"example/GameMIDlet.class": {0xca, 0xfe, 0xba, 0xbe},
	})
	_, err := NewInspector().OpenResource(context.Background(), bytes.NewReader(archive), int64(len(archive)), "missing")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want fs.ErrNotExist", err)
	}
}

func TestParseManifestJoinsContinuationLines(t *testing.T) {
	attributes, err := parseManifest(bytes.NewBufferString("MIDlet-Name: Diamond\r\n Rush\r\n\r\n"), 1024)
	if err != nil {
		t.Fatalf("parseManifest returned an error: %v", err)
	}
	if got := attributes.value("midlet-name"); got != "DiamondRush" {
		t.Fatalf("MIDlet-Name = %q, want DiamondRush", got)
	}
}

func buildArchive(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var destination bytes.Buffer
	writer := zip.NewWriter(&destination)
	for name, contents := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatalf("create ZIP entry: %v", err)
		}
		if _, err := entry.Write(contents); err != nil {
			t.Fatalf("write ZIP entry: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close ZIP: %v", err)
	}
	return destination.Bytes()
}
