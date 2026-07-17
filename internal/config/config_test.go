package config

import (
	"log/slog"
	"testing"
)

func TestFromLookupEnv(t *testing.T) {
	cfg, err := FromLookupEnv(func(key string) (string, bool) {
		return "debug", key == envLogLevel
	})
	if err != nil {
		t.Fatalf("FromLookupEnv returned an error: %v", err)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("LogLevel = %v, want debug", cfg.LogLevel)
	}
}

func TestFromLookupEnvRejectsUnknownLevel(t *testing.T) {
	_, err := FromLookupEnv(func(string) (string, bool) { return "verbose", true })
	if err == nil {
		t.Fatal("expected invalid log level to fail")
	}
}
