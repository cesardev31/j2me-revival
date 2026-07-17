// Package config owns process-level configuration and validation.
package config

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

const envLogLevel = "J2ME_REVIVAL_LOG_LEVEL"

// Config contains host-process settings. Emulated device settings will live in
// a separate domain model once that subsystem is designed.
type Config struct {
	LogLevel slog.Level
}

// Default returns safe settings suitable for local desktop execution.
func Default() Config {
	return Config{LogLevel: slog.LevelInfo}
}

// FromEnvironment builds configuration without mutating global process state.
func FromEnvironment() (Config, error) {
	return FromLookupEnv(os.LookupEnv)
}

// FromLookupEnv builds configuration from an injected environment lookup.
func FromLookupEnv(lookup func(string) (string, bool)) (Config, error) {
	cfg := Default()
	value, ok := lookup(envLogLevel)
	if !ok || strings.TrimSpace(value) == "" {
		return cfg, nil
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(strings.TrimSpace(value))); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", envLogLevel, err)
	}
	return cfg, nil
}

// WriteExample writes a documented environment configuration template.
func WriteExample(w io.Writer) error {
	_, err := fmt.Fprintln(w, "J2ME_REVIVAL_LOG_LEVEL=info")
	return err
}
