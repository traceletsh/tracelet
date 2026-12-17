package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(envFrom(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := HTTP{
		Port:               8080,
		ReadHeaderTimeout:  10 * time.Second,
		IdleTimeout:        120 * time.Second,
		ShutdownTimeout:    15 * time.Second,
		HealthcheckTimeout: 5 * time.Second,
	}
	if cfg.HTTP != want {
		t.Errorf("HTTP = %+v, want %+v", cfg.HTTP, want)
	}
	if got := cfg.PublicURL.String(); got != "http://localhost:8080" {
		t.Errorf("PublicURL = %q", got)
	}
	if got := cfg.IngestURL.String(); got != "http://localhost:8080" {
		t.Errorf("IngestURL = %q, want the public URL", got)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	wantDB := DB{
		URL:             "sqlite://data/tracelet.db",
		MaxOpenConns:    10,
		ConnMaxLifetime: 30 * time.Minute,
		ConnectTimeout:  10 * time.Second,
		BusyTimeout:     5 * time.Second,
		AutoMigrate:     true,
	}
	if cfg.DB != wantDB {
		t.Errorf("DB = %+v, want %+v", cfg.DB, wantDB)
	}
	wantAuth := Auth{
		SessionTTL:        30 * 24 * time.Hour,
		PasswordMinLength: 8,
		LoginMaxAttempts:  10,
		LoginWindow:       15 * time.Minute,
		InviteTTL:         7 * 24 * time.Hour,
	}
	if cfg.Auth != wantAuth {
		t.Errorf("Auth = %+v, want %+v", cfg.Auth, wantAuth)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v", cfg.LogLevel)
	}
	if cfg.LogFormat != LogFormatText {
		t.Errorf("LogFormat = %q", cfg.LogFormat)
	}
	if !cfg.WebEnabled {
		t.Error("WebEnabled = false, want true")
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{
		"TRACELET_HTTP_HOST":                "127.0.0.1",
		"TRACELET_HTTP_PORT":                "9000",
		"TRACELET_HTTP_READ_HEADER_TIMEOUT": "5s",
		"TRACELET_HTTP_IDLE_TIMEOUT":        "1m",
		"TRACELET_SHUTDOWN_TIMEOUT":         "30s",
		"TRACELET_HEALTHCHECK_TIMEOUT":      "2s",
		"TRACELET_PUBLIC_URL":               "https://errors.example.com/tracelet/",
		"TRACELET_INGEST_URL":               "https://ingest.example.com/",
		"TRACELET_DATA_DIR":                 "/var/lib/tracelet",
		"TRACELET_DATABASE_URL":             "postgres://u:p@db/tracelet",
		"TRACELET_LOG_LEVEL":                "debug",
		"TRACELET_LOG_FORMAT":               "JSON",
		"TRACELET_WEB_ENABLED":              "false",
		"TRACELET_DB_MAX_OPEN_CONNS":        "3",
		"TRACELET_DB_CONN_MAX_LIFETIME":     "1h",
		"TRACELET_DB_CONNECT_TIMEOUT":       "3s",
		"TRACELET_DB_BUSY_TIMEOUT":          "2s",
		"TRACELET_DB_AUTO_MIGRATE":          "false",
		"TRACELET_SESSION_TTL":              "12h",
		"TRACELET_ALLOW_SIGNUP":             "true",
		"TRACELET_PASSWORD_MIN_LENGTH":      "12",
		"TRACELET_LOGIN_MAX_ATTEMPTS":       "3",
		"TRACELET_LOGIN_WINDOW":             "1m",
		"TRACELET_INVITE_TTL":               "48h",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := HTTP{
		Host:               "127.0.0.1",
		Port:               9000,
		ReadHeaderTimeout:  5 * time.Second,
		IdleTimeout:        time.Minute,
		ShutdownTimeout:    30 * time.Second,
		HealthcheckTimeout: 2 * time.Second,
	}
	if cfg.HTTP != want {
		t.Errorf("HTTP = %+v, want %+v", cfg.HTTP, want)
	}
	if got := cfg.HTTP.Addr(); got != "127.0.0.1:9000" {
		t.Errorf("Addr() = %q", got)
	}
	if got := cfg.PublicURL.String(); got != "https://errors.example.com/tracelet" {
		t.Errorf("PublicURL = %q (trailing slash should be trimmed)", got)
	}
	if got := cfg.IngestURL.String(); got != "https://ingest.example.com" {
		t.Errorf("IngestURL = %q", got)
	}
	wantDB := DB{
		URL:             "postgres://u:p@db/tracelet",
		MaxOpenConns:    3,
		ConnMaxLifetime: time.Hour,
		ConnectTimeout:  3 * time.Second,
		BusyTimeout:     2 * time.Second,
		AutoMigrate:     false,
	}
	if cfg.DB != wantDB {
		t.Errorf("DB = %+v, want %+v", cfg.DB, wantDB)
	}
	wantAuth := Auth{
		SessionTTL:        12 * time.Hour,
		AllowSignup:       true,
		PasswordMinLength: 12,
		LoginMaxAttempts:  3,
		LoginWindow:       time.Minute,
		InviteTTL:         48 * time.Hour,
	}
	if cfg.Auth != wantAuth {
		t.Errorf("Auth = %+v, want %+v", cfg.Auth, wantAuth)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v", cfg.LogLevel)
	}
	if cfg.LogFormat != LogFormatJSON {
		t.Errorf("LogFormat = %q", cfg.LogFormat)
	}
	if cfg.WebEnabled {
		t.Error("WebEnabled = true, want false")
	}
}

func TestLoadDatabaseURLFollowsDataDir(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{"TRACELET_DATA_DIR": "/data"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DB.URL != "sqlite:///data/tracelet.db" {
		t.Errorf("DB.URL = %q", cfg.DB.URL)
	}
}

func TestLoadPublicURLFollowsPort(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{"TRACELET_HTTP_PORT": "9090"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.PublicURL.String(); got != "http://localhost:9090" {
		t.Errorf("PublicURL = %q", got)
	}
	if got := cfg.HTTP.Addr(); got != ":9090" {
		t.Errorf("Addr() = %q", got)
	}
}

func TestLoadInvalid(t *testing.T) {
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"relative public url":  {map[string]string{"TRACELET_PUBLIC_URL": "localhost:8000"}, "TRACELET_PUBLIC_URL"},
		"ftp public url":       {map[string]string{"TRACELET_PUBLIC_URL": "ftp://x"}, "TRACELET_PUBLIC_URL"},
		"query in public url":  {map[string]string{"TRACELET_PUBLIC_URL": "https://x?a=b"}, "TRACELET_PUBLIC_URL"},
		"relative ingest url":  {map[string]string{"TRACELET_INGEST_URL": "ingest.example.com"}, "TRACELET_INGEST_URL"},
		"bad log level":        {map[string]string{"TRACELET_LOG_LEVEL": "loud"}, "TRACELET_LOG_LEVEL"},
		"bad log format":       {map[string]string{"TRACELET_LOG_FORMAT": "xml"}, "TRACELET_LOG_FORMAT"},
		"non-numeric port":     {map[string]string{"TRACELET_HTTP_PORT": "http"}, "TRACELET_HTTP_PORT"},
		"port out of range":    {map[string]string{"TRACELET_HTTP_PORT": "70000"}, "TRACELET_HTTP_PORT"},
		"zero max conns":       {map[string]string{"TRACELET_DB_MAX_OPEN_CONNS": "0"}, "TRACELET_DB_MAX_OPEN_CONNS"},
		"zero login attempts":  {map[string]string{"TRACELET_LOGIN_MAX_ATTEMPTS": "0"}, "TRACELET_LOGIN_MAX_ATTEMPTS"},
		"negative session ttl": {map[string]string{"TRACELET_SESSION_TTL": "-1h"}, "TRACELET_SESSION_TTL"},
		"bad bool":             {map[string]string{"TRACELET_WEB_ENABLED": "maybe"}, "TRACELET_WEB_ENABLED"},
		"bad duration":         {map[string]string{"TRACELET_SHUTDOWN_TIMEOUT": "soon"}, "TRACELET_SHUTDOWN_TIMEOUT"},
		"zero duration":        {map[string]string{"TRACELET_HTTP_IDLE_TIMEOUT": "0s"}, "TRACELET_HTTP_IDLE_TIMEOUT"},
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
