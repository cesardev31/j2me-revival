package logger

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestNewHonorsLevel(t *testing.T) {
	var output bytes.Buffer
	log := New(&output, slog.LevelInfo)
	log.Debug("hidden")
	log.Info("visible")
	if strings.Contains(output.String(), "hidden") || !strings.Contains(output.String(), "visible") {
		t.Fatalf("unexpected logger output: %q", output.String())
	}
}
