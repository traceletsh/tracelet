package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"
	"strings"
)

type LogFormat string

const (
	LogFormatText LogFormat = "text"
	LogFormatJSON LogFormat = "json"
)

type Config struct {
	Addr        string
	PublicURL   *url.URL
	DataDir     string
	DatabaseURL string
	LogLevel    slog.Level
	LogFormat   LogFormat
}

const (
	defaultAddr      = ":8000"
	defaultPublicURL = "http://localhost:8000"
	defaultDataDir   = "./data"
)

// Load reports all invalid settings at once rather than stopping at the first.
func Load(getenv func(string) string) (*Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	var errs []error
	cfg := &Config{
		Addr:    get("TRACELET_ADDR", defaultAddr),
		DataDir: get("TRACELET_DATA_DIR", defaultDataDir),
	}

	publicURL, err := parsePublicURL(get("TRACELET_PUBLIC_URL", defaultPublicURL))
	if err != nil {
		errs = append(errs, err)
	}
	cfg.PublicURL = publicURL

	cfg.DatabaseURL = get("TRACELET_DATABASE_URL", "sqlite://"+filepath.ToSlash(filepath.Join(cfg.DataDir, "tracelet.db")))

	if err := cfg.LogLevel.UnmarshalText([]byte(get("TRACELET_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("TRACELET_LOG_LEVEL: %w", err))
	}

	switch f := LogFormat(strings.ToLower(get("TRACELET_LOG_FORMAT", string(LogFormatText)))); f {
	case LogFormatText, LogFormatJSON:
		cfg.LogFormat = f
	default:
		errs = append(errs, fmt.Errorf("TRACELET_LOG_FORMAT: must be %q or %q, got %q", LogFormatText, LogFormatJSON, f))
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}

func parsePublicURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("TRACELET_PUBLIC_URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("TRACELET_PUBLIC_URL: must be an absolute http(s) URL, got %q", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("TRACELET_PUBLIC_URL: must not contain a query or fragment, got %q", raw)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u, nil
}
