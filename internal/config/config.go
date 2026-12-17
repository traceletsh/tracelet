package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type LogFormat string

const (
	LogFormatText LogFormat = "text"
	LogFormatJSON LogFormat = "json"
)

type Config struct {
	HTTP      HTTP
	PublicURL *url.URL
	// IngestURL is where SDKs send events, so it is the host in every DSN. It can differ from
	// PublicURL when ingestion has its own hostname.
	IngestURL  *url.URL
	DataDir    string
	DB         DB
	Auth       Auth
	LogLevel   slog.Level
	LogFormat  LogFormat
	WebEnabled bool
}

type HTTP struct {
	Host               string
	Port               int
	ReadHeaderTimeout  time.Duration
	IdleTimeout        time.Duration
	ShutdownTimeout    time.Duration
	HealthcheckTimeout time.Duration
}

type DB struct {
	URL             string
	MaxOpenConns    int
	ConnMaxLifetime time.Duration
	ConnectTimeout  time.Duration
	BusyTimeout     time.Duration
	AutoMigrate     bool
}

type Auth struct {
	SessionTTL        time.Duration
	AllowSignup       bool
	PasswordMinLength int
	LoginMaxAttempts  int
	LoginWindow       time.Duration
	InviteTTL         time.Duration
}

func (h HTTP) Addr() string {
	return net.JoinHostPort(h.Host, strconv.Itoa(h.Port))
}

// Load reports all invalid settings at once rather than stopping at the first.
func Load(getenv func(string) string) (*Config, error) {
	l := loader{getenv: getenv}

	cfg := &Config{
		HTTP: HTTP{
			Host:               l.string("TRACELET_HTTP_HOST", ""),
			Port:               l.port("TRACELET_HTTP_PORT", 8080),
			ReadHeaderTimeout:  l.duration("TRACELET_HTTP_READ_HEADER_TIMEOUT", 10*time.Second),
			IdleTimeout:        l.duration("TRACELET_HTTP_IDLE_TIMEOUT", 120*time.Second),
			ShutdownTimeout:    l.duration("TRACELET_SHUTDOWN_TIMEOUT", 15*time.Second),
			HealthcheckTimeout: l.duration("TRACELET_HEALTHCHECK_TIMEOUT", 5*time.Second),
		},
		DataDir:    l.string("TRACELET_DATA_DIR", "./data"),
		LogLevel:   l.logLevel("TRACELET_LOG_LEVEL", slog.LevelInfo),
		LogFormat:  l.logFormat("TRACELET_LOG_FORMAT", LogFormatText),
		WebEnabled: l.bool("TRACELET_WEB_ENABLED", true),
	}
	cfg.PublicURL = l.publicURL("TRACELET_PUBLIC_URL", "http://localhost:"+strconv.Itoa(cfg.HTTP.Port))
	if cfg.PublicURL != nil {
		cfg.IngestURL = l.publicURL("TRACELET_INGEST_URL", cfg.PublicURL.String())
	}
	cfg.DB = DB{
		URL: l.string("TRACELET_DATABASE_URL",
			"sqlite://"+filepath.ToSlash(filepath.Join(cfg.DataDir, "tracelet.db"))),
		MaxOpenConns:    l.positiveInt("TRACELET_DB_MAX_OPEN_CONNS", 10),
		ConnMaxLifetime: l.duration("TRACELET_DB_CONN_MAX_LIFETIME", 30*time.Minute),
		ConnectTimeout:  l.duration("TRACELET_DB_CONNECT_TIMEOUT", 10*time.Second),
		BusyTimeout:     l.duration("TRACELET_DB_BUSY_TIMEOUT", 5*time.Second),
		AutoMigrate:     l.bool("TRACELET_DB_AUTO_MIGRATE", true),
	}
	cfg.Auth = Auth{
		SessionTTL:        l.duration("TRACELET_SESSION_TTL", 30*24*time.Hour),
		AllowSignup:       l.bool("TRACELET_ALLOW_SIGNUP", false),
		PasswordMinLength: l.positiveInt("TRACELET_PASSWORD_MIN_LENGTH", 8),
		LoginMaxAttempts:  l.positiveInt("TRACELET_LOGIN_MAX_ATTEMPTS", 10),
		LoginWindow:       l.duration("TRACELET_LOGIN_WINDOW", 15*time.Minute),
		InviteTTL:         l.duration("TRACELET_INVITE_TTL", 7*24*time.Hour),
	}

	if err := errors.Join(l.errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}

type loader struct {
	getenv func(string) string
	errs   []error
}

func (l *loader) lookup(key string) (string, bool) {
	v := strings.TrimSpace(l.getenv(key))
	return v, v != ""
}

func (l *loader) fail(key string, err error) {
	l.errs = append(l.errs, fmt.Errorf("%s: %w", key, err))
}

func (l *loader) string(key, def string) string {
	if v, ok := l.lookup(key); ok {
		return v
	}
	return def
}

func (l *loader) bool(key string, def bool) bool {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		l.fail(key, fmt.Errorf("must be true or false, got %q", v))
		return def
	}
	return b
}

func (l *loader) positiveInt(key string, def int) int {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		l.fail(key, fmt.Errorf("must be a positive integer, got %q", v))
		return def
	}
	return n
}

func (l *loader) port(key string, def int) int {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	p, err := strconv.Atoi(v)
	if err != nil || p < 1 || p > 65535 {
		l.fail(key, fmt.Errorf("must be a port number between 1 and 65535, got %q", v))
		return def
	}
	return p
}

func (l *loader) duration(key string, def time.Duration) time.Duration {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		l.fail(key, err)
		return def
	}
	if d <= 0 {
		l.fail(key, fmt.Errorf("must be positive, got %q", v))
		return def
	}
	return d
}

func (l *loader) logLevel(key string, def slog.Level) slog.Level {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(v)); err != nil {
		l.fail(key, err)
		return def
	}
	return lvl
}

func (l *loader) logFormat(key string, def LogFormat) LogFormat {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	switch f := LogFormat(strings.ToLower(v)); f {
	case LogFormatText, LogFormatJSON:
		return f
	default:
		l.fail(key, fmt.Errorf("must be %q or %q, got %q", LogFormatText, LogFormatJSON, v))
		return def
	}
}

func (l *loader) publicURL(key, def string) *url.URL {
	raw := l.string(key, def)
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		l.fail(key, err)
	case (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		l.fail(key, fmt.Errorf("must be an absolute http(s) URL, got %q", raw))
	case u.RawQuery != "" || u.Fragment != "":
		l.fail(key, fmt.Errorf("must not contain a query or fragment, got %q", raw))
	default:
		u.Path = strings.TrimRight(u.Path, "/")
		return u
	}
	return nil
}
