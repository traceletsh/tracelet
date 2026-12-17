package config

import (
	"log/slog"
	"strings"
	"testing"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(envFrom(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != ":8000" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if got := cfg.PublicURL.String(); got != "http://localhost:8000" {
		t.Errorf("PublicURL = %q", got)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if cfg.DatabaseURL != "sqlite://data/tracelet.db" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v", cfg.LogLevel)
	}
	if cfg.LogFormat != LogFormatText {
		t.Errorf("LogFormat = %q", cfg.LogFormat)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{
		"TRACELET_ADDR":         "127.0.0.1:9000",
		"TRACELET_PUBLIC_URL":   "https://errors.example.com/tracelet/",
		"TRACELET_DATA_DIR":     "/var/lib/tracelet",
		"TRACELET_DATABASE_URL": "postgres://u:p@db/tracelet",
		"TRACELET_LOG_LEVEL":    "debug",
		"TRACELET_LOG_FORMAT":   "JSON",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != "127.0.0.1:9000" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if got := cfg.PublicURL.String(); got != "https://errors.example.com/tracelet" {
		t.Errorf("PublicURL = %q (trailing slash should be trimmed)", got)
	}
	if cfg.DatabaseURL != "postgres://u:p@db/tracelet" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v", cfg.LogLevel)
	}
	if cfg.LogFormat != LogFormatJSON {
		t.Errorf("LogFormat = %q", cfg.LogFormat)
	}
}

func TestLoadDatabaseURLFollowsDataDir(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{"TRACELET_DATA_DIR": "/data"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DatabaseURL != "sqlite:///data/tracelet.db" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
}

func TestLoadInvalid(t *testing.T) {
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"relative public url": {map[string]string{"TRACELET_PUBLIC_URL": "localhost:8000"}, "TRACELET_PUBLIC_URL"},
		"ftp public url":      {map[string]string{"TRACELET_PUBLIC_URL": "ftp://x"}, "TRACELET_PUBLIC_URL"},
		"query in public url": {map[string]string{"TRACELET_PUBLIC_URL": "https://x?a=b"}, "TRACELET_PUBLIC_URL"},
		"bad log level":       {map[string]string{"TRACELET_LOG_LEVEL": "loud"}, "TRACELET_LOG_LEVEL"},
		"bad log format":      {map[string]string{"TRACELET_LOG_FORMAT": "xml"}, "TRACELET_LOG_FORMAT"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(envFrom(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mention of %s", err, tc.want)
			}
		})
	}
}

func TestLoadReportsAllErrors(t *testing.T) {
	_, err := Load(envFrom(map[string]string{
		"TRACELET_LOG_LEVEL":  "loud",
		"TRACELET_LOG_FORMAT": "xml",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, key := range []string{"TRACELET_LOG_LEVEL", "TRACELET_LOG_FORMAT"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error %q does not mention %s", err, key)
		}
	}
}
