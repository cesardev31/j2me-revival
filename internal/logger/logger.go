// Package logger constructs structured loggers for engine adapters.
package logger

import (
	"io"
	"log/slog"
)

// New returns a structured logger with no global registration or hidden state.
func New(output io.Writer, level slog.Leveler) *slog.Logger {
	handler := slog.NewTextHandler(output, &slog.HandlerOptions{Level: level})
	return slog.New(handler)
}
