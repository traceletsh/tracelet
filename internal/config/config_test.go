package config

import (
	"log/slog"
	"reflect"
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
		ReadTimeout:        2 * time.Minute,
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
	wantDatabase := Database{
		URL:             "sqlite://data/tracelet.db",
		MaxOpenConns:    10,
		ConnMaxLifetime: 30 * time.Minute,
		ConnectTimeout:  10 * time.Second,
		BusyTimeout:     5 * time.Second,
		AutoMigrate:     true,
	}
	if cfg.Database != wantDatabase {
		t.Errorf("Database = %+v, want %+v", cfg.Database, wantDatabase)
	}
	wantAuth := Auth{
		LoginSessionTTL:          30 * 24 * time.Hour,
		PasswordMinLength:        8,
		LoginMaxAttempts:         10,
		LoginWindow:              15 * time.Minute,
		InviteTTL:                7 * 24 * time.Hour,
		LoginMaxConcurrentHashes: 4,
	}
	if cfg.Auth != wantAuth {
		t.Errorf("Auth = %+v, want %+v", cfg.Auth, wantAuth)
	}
	wantIngest := Ingest{
		MaxCompressedSize:     20 << 20,
		MaxDecompressedSize:   100 << 20,
		MaxConcurrentRequests: 32,
		ReservedErrorRequests: 8,
		MaxEventSize:          1 << 20,
		BatchWindow:           10 * time.Millisecond,
		BatchSize:             500,
		Buffer:                10000,
		CommitTimeout:         10 * time.Second,
		KeyCacheTTL:           30 * time.Second,
	}
	if cfg.Ingest != wantIngest {
		t.Errorf("Ingest = %+v, want %+v", cfg.Ingest, wantIngest)
	}
	wantProcessing := Processing{
		Workers:         1,
		BatchSize:       1000,
		PollInterval:    time.Second,
		Lease:           5 * time.Minute,
		MaxAttempts:     5,
		RetryDelay:      10 * time.Second,
		FailedRetention: 7 * 24 * time.Hour,
		MaxClockSkew:    time.Minute,
		MaxEventAge:     30 * 24 * time.Hour,
		MaxTagValues:    1000,
	}
	if want := (Uptime{Workers: 10, PollInterval: time.Second, MaxPerProject: 50, RetentionDays: 30, CertWarningDays: 14}); cfg.Uptime != want {
		t.Errorf("Uptime = %+v, want %+v", cfg.Uptime, want)
	}
	if cfg.Processing != wantProcessing {
		t.Errorf("Processing = %+v, want %+v", cfg.Processing, wantProcessing)
	}
	if want := (Issues{SnoozeInterval: time.Minute}); cfg.Issues != want {
		t.Errorf("Issues = %+v, want %+v", cfg.Issues, want)
	}
	wantAlerts := Alerts{
		BatchSize:            20,
		PollInterval:         10 * time.Second,
		Lease:                5 * time.Minute,
		Timeout:              10 * time.Second,
		MaxAttempts:          8,
		RetryDelay:           30 * time.Second,
		Retention:            30 * 24 * time.Hour,
		SpikeCooldown:        time.Hour,
		AllowPrivateNetworks: false,
	}
	if cfg.Alerts != wantAlerts {
		t.Errorf("Alerts = %+v, want %+v", cfg.Alerts, wantAlerts)
	}
	wantSummary := WeeklySummary{Enabled: true, Day: time.Monday, Hour: 9, PollInterval: 5 * time.Minute}
	if cfg.WeeklySummary != wantSummary {
		t.Errorf("WeeklySummary = %+v, want %+v", cfg.WeeklySummary, wantSummary)
	}
	if cfg.Storage != (Storage{Backend: StorageDatabase, CheckTimeout: 30 * time.Second}) {
		t.Errorf("Storage = %+v", cfg.Storage)
	}
	if cfg.SourceMaps != (SourceMaps{
		MaxBundleSize: 256 << 20, MaxFiles: 10000, MaxFileSize: 128 << 20, Retention: 90 * 24 * time.Hour,
		UploadExpiry: 24 * time.Hour, CacheSize: 256 << 20, LookupTTL: time.Minute,
	}) {
		t.Errorf("SourceMaps = %+v", cfg.SourceMaps)
	}
	if want := (Errors{RetentionDays: 90, MaxEventsPerIssue: 10000}); cfg.Errors != want {
		t.Errorf("Errors = %+v, want %+v", cfg.Errors, want)
	}
	if want := (Retention{Interval: time.Hour}); cfg.Retention != want {
		t.Errorf("Retention = %+v, want %+v", cfg.Retention, want)
	}
	if want := (Traces{RetentionDays: 30, MaxSpans: 1000, MaxExportSpans: 10000}); cfg.Traces != want {
		t.Errorf("Traces = %+v, want %+v", cfg.Traces, want)
	}
	if o := cfg.OTLP; !o.GRPCEnabled || o.GRPCAddr() != ":4317" {
		t.Errorf("OTLP = %+v", o)
	}
	if got := cfg.IngestGRPCURL.String(); got != "http://localhost:4317" {
		t.Errorf("IngestGRPCURL = %q", got)
	}
	if want := (Logs{RetentionDays: 14, MaxBodySize: 8 << 10, MaxAttributes: 128, MaxExportRecords: 10000}); cfg.Logs != want {
		t.Errorf("Logs = %+v, want %+v", cfg.Logs, want)
	}
	if want := (ReleaseHealth{SessionTTL: 24 * time.Hour}); cfg.ReleaseHealth != want {
		t.Errorf("ReleaseHealth = %+v, want %+v", cfg.ReleaseHealth, want)
	}
	if want := (Crons{CheckInterval: 30 * time.Second, MaxPerProject: 100}); cfg.Crons != want {
		t.Errorf("Crons = %+v, want %+v", cfg.Crons, want)
	}
	if want := (ServerLog{Level: slog.LevelInfo, Format: LogFormatText}); cfg.ServerLog != want {
		t.Errorf("ServerLog = %+v, want %+v", cfg.ServerLog, want)
	}
	if !cfg.WebEnabled {
		t.Error("WebEnabled = false, want true")
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{
		"TRACELET_HTTP_HOST":                      "127.0.0.1",
		"TRACELET_HTTP_PORT":                      "9000",
		"TRACELET_HTTP_READ_HEADER_TIMEOUT":       "5s",
		"TRACELET_HTTP_READ_TIMEOUT":              "30s",
		"TRACELET_HTTP_IDLE_TIMEOUT":              "1m",
		"TRACELET_SHUTDOWN_TIMEOUT":               "30s",
		"TRACELET_HEALTHCHECK_TIMEOUT":            "2s",
		"TRACELET_PUBLIC_URL":                     "https://errors.example.com/tracelet/",
		"TRACELET_INGEST_URL":                     "https://ingest.example.com/",
		"TRACELET_DATA_DIR":                       "/var/lib/tracelet",
		"TRACELET_DATABASE_URL":                   "postgres://u:p@db/tracelet",
		"TRACELET_SERVER_LOG_LEVEL":               "debug",
		"TRACELET_SERVER_LOG_FORMAT":              "JSON",
		"TRACELET_WEB_ENABLED":                    "false",
		"TRACELET_STORAGE_BACKEND":                "S3",
		"TRACELET_STORAGE_S3_ENDPOINT":            "http://minio:9000",
		"TRACELET_STORAGE_S3_BUCKET":              "tracelet",
		"TRACELET_STORAGE_S3_REGION":              "eu-west-1",
		"TRACELET_STORAGE_S3_ACCESS_KEY_ID":       "key",
		"TRACELET_STORAGE_S3_SECRET_ACCESS_KEY":   "secret",
		"TRACELET_STORAGE_S3_PATH_STYLE":          "true",
		"TRACELET_STORAGE_CHECK_TIMEOUT":          "5s",
		"TRACELET_SOURCEMAPS_MAX_BUNDLE_SIZE":     "64MiB",
		"TRACELET_SOURCEMAPS_CACHE_SIZE":          "32MiB",
		"TRACELET_SOURCEMAPS_LOOKUP_TTL":          "5s",
		"TRACELET_SOURCEMAPS_MAX_FILES":           "100",
		"TRACELET_SOURCEMAPS_MAX_FILE_SIZE":       "8MiB",
		"TRACELET_SOURCEMAPS_RETENTION":           "720h",
		"TRACELET_SOURCEMAPS_UPLOAD_EXPIRY":       "2h",
		"TRACELET_DATABASE_MAX_OPEN_CONNS":        "3",
		"TRACELET_DATABASE_CONN_MAX_LIFETIME":     "1h",
		"TRACELET_DATABASE_CONNECT_TIMEOUT":       "3s",
		"TRACELET_DATABASE_BUSY_TIMEOUT":          "2s",
		"TRACELET_DATABASE_AUTO_MIGRATE":          "false",
		"TRACELET_LOGIN_SESSION_TTL":              "12h",
		"TRACELET_SIGNUP_ENABLED":                 "true",
		"TRACELET_PASSWORD_MIN_LENGTH":            "12",
		"TRACELET_LOGIN_MAX_ATTEMPTS":             "3",
		"TRACELET_LOGIN_WINDOW":                   "1m",
		"TRACELET_LOGIN_MAX_CONCURRENT_HASHES":    "2",
		"TRACELET_INVITE_TTL":                     "48h",
		"TRACELET_INGEST_MAX_COMPRESSED_SIZE":     "10MB",
		"TRACELET_INGEST_MAX_DECOMPRESSED_SIZE":   "1GiB",
		"TRACELET_INGEST_MAX_CONCURRENT_REQUESTS": "8",
		"TRACELET_INGEST_MAX_EVENT_SIZE":          "524288",
		"TRACELET_INGEST_RESERVED_ERROR_REQUESTS": "2",
		"TRACELET_INGEST_BATCH_WINDOW":            "5ms",
		"TRACELET_INGEST_BATCH_SIZE":              "100",
		"TRACELET_INGEST_BUFFER":                  "50",
		"TRACELET_INGEST_COMMIT_TIMEOUT":          "3s",
		"TRACELET_INGEST_KEY_CACHE_TTL":           "1m",
		"TRACELET_PROCESSING_WORKERS":             "4",
		"TRACELET_PROCESSING_BATCH_SIZE":          "20",
		"TRACELET_PROCESSING_POLL_INTERVAL":       "250ms",
		"TRACELET_PROCESSING_LEASE":               "30s",
		"TRACELET_PROCESSING_MAX_ATTEMPTS":        "2",
		"TRACELET_PROCESSING_RETRY_DELAY":         "1m",
		"TRACELET_PROCESSING_FAILED_RETENTION":    "30d",
		"TRACELET_PROCESSING_MAX_CLOCK_SKEW":      "5m",
		"TRACELET_PROCESSING_MAX_EVENT_AGE":       "14d",
		"TRACELET_PROCESSING_MAX_TAG_VALUES":      "50",
		"TRACELET_ISSUES_SNOOZE_INTERVAL":         "10s",
		"TRACELET_ERRORS_RETENTION_DAYS":          "14",
		"TRACELET_ERRORS_MAX_EVENTS_PER_ISSUE":    "500",
		"TRACELET_RETENTION_INTERVAL":             "15m",
		"TRACELET_TRACES_RETENTION_DAYS":          "7",
		"TRACELET_TRACES_MAX_SPANS":               "200",
		"TRACELET_TRACES_MAX_EXPORT_SPANS":        "300",
		"TRACELET_TRACES_RATE_LIMIT":              "10000/1m",
		"TRACELET_OTLP_GRPC_ENABLED":              "false",
		"TRACELET_OTLP_GRPC_HOST":                 "127.0.0.1",
		"TRACELET_OTLP_GRPC_PORT":                 "14317",
		"TRACELET_LOGS_RETENTION_DAYS":            "3",
		"TRACELET_LOGS_MAX_BODY_SIZE":             "2KiB",
		"TRACELET_LOGS_MAX_ATTRIBUTES":            "16",
		"TRACELET_LOGS_MAX_EXPORT_RECORDS":        "400",
		"TRACELET_LOGS_RATE_LIMIT":                "500/1h",
		"TRACELET_RELEASE_HEALTH_SESSION_TTL":     "6h",
		"TRACELET_CRONS_CHECK_INTERVAL":           "10s",
		"TRACELET_CRONS_MAX_PER_PROJECT":          "20",
		"TRACELET_ALERTS_BATCH_SIZE":              "5",
		"TRACELET_ALERTS_POLL_INTERVAL":           "1s",
		"TRACELET_ALERTS_LEASE":                   "1m",
		"TRACELET_ALERTS_TIMEOUT":                 "3s",
		"TRACELET_ALERTS_MAX_ATTEMPTS":            "3",
		"TRACELET_ALERTS_RETRY_DELAY":             "5s",
		"TRACELET_ALERTS_RETENTION":               "7d",
		"TRACELET_ALERTS_ALLOW_PRIVATE_NETWORKS":  "true",
		"TRACELET_ALERTS_SPIKE_COOLDOWN":          "30m",
		"TRACELET_SMTP_HOST":                      "smtp.example.com",
		"TRACELET_SMTP_PORT":                      "465",
		"TRACELET_SMTP_USERNAME":                  "u",
		"TRACELET_SMTP_PASSWORD":                  "p",
		"TRACELET_SMTP_FROM":                      "Tracelet <alerts@example.com>",
		"TRACELET_SMTP_SECURITY":                  "tls",
		"TRACELET_WEEKLY_SUMMARY_ENABLED":         "false",
		"TRACELET_WEEKLY_SUMMARY_DAY":             "Friday",
		"TRACELET_WEEKLY_SUMMARY_HOUR":            "0",
		"TRACELET_WEEKLY_SUMMARY_POLL_INTERVAL":   "1m",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := HTTP{
		Host:               "127.0.0.1",
		Port:               9000,
		ReadHeaderTimeout:  5 * time.Second,
		ReadTimeout:        30 * time.Second,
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
	wantDatabase := Database{
		URL:             "postgres://u:p@db/tracelet",
		MaxOpenConns:    3,
		ConnMaxLifetime: time.Hour,
		ConnectTimeout:  3 * time.Second,
		BusyTimeout:     2 * time.Second,
		AutoMigrate:     false,
	}
	if cfg.Database != wantDatabase {
		t.Errorf("Database = %+v, want %+v", cfg.Database, wantDatabase)
	}
	wantAuth := Auth{
		LoginSessionTTL:          12 * time.Hour,
		SignupEnabled:            true,
		PasswordMinLength:        12,
		LoginMaxAttempts:         3,
		LoginWindow:              time.Minute,
		InviteTTL:                48 * time.Hour,
		LoginMaxConcurrentHashes: 2,
	}
	if cfg.Auth != wantAuth {
		t.Errorf("Auth = %+v, want %+v", cfg.Auth, wantAuth)
	}
	wantIngest := Ingest{
		MaxCompressedSize:     10_000_000,
		MaxDecompressedSize:   1 << 30,
		MaxConcurrentRequests: 8,
		ReservedErrorRequests: 2,
		MaxEventSize:          524288,
		BatchWindow:           5 * time.Millisecond,
		BatchSize:             100,
		Buffer:                50,
		CommitTimeout:         3 * time.Second,
		KeyCacheTTL:           time.Minute,
	}
	if cfg.Ingest != wantIngest {
		t.Errorf("Ingest = %+v, want %+v", cfg.Ingest, wantIngest)
	}
	wantProcessing := Processing{
		Workers:         4,
		BatchSize:       20,
		PollInterval:    250 * time.Millisecond,
		Lease:           30 * time.Second,
		MaxAttempts:     2,
		RetryDelay:      time.Minute,
		FailedRetention: 30 * 24 * time.Hour,
		MaxClockSkew:    5 * time.Minute,
		MaxEventAge:     14 * 24 * time.Hour,
		MaxTagValues:    50,
	}
	if cfg.Processing != wantProcessing {
		t.Errorf("Processing = %+v, want %+v", cfg.Processing, wantProcessing)
	}
	if want := (Issues{SnoozeInterval: 10 * time.Second}); cfg.Issues != want {
		t.Errorf("Issues = %+v, want %+v", cfg.Issues, want)
	}
	wantAlerts := Alerts{
		BatchSize:            5,
		PollInterval:         time.Second,
		Lease:                time.Minute,
		Timeout:              3 * time.Second,
		MaxAttempts:          3,
		RetryDelay:           5 * time.Second,
		Retention:            7 * 24 * time.Hour,
		SpikeCooldown:        30 * time.Minute,
		AllowPrivateNetworks: true,
	}
	if cfg.Alerts != wantAlerts {
		t.Errorf("Alerts = %+v, want %+v", cfg.Alerts, wantAlerts)
	}
	wantSMTP := SMTP{Host: "smtp.example.com", Port: 465, Username: "u", Password: "p", From: "Tracelet <alerts@example.com>", Security: SMTPTLS}
	if cfg.SMTP != wantSMTP || !cfg.SMTP.Enabled() {
		t.Errorf("SMTP = %+v, want %+v", cfg.SMTP, wantSMTP)
	}
	wantSummary := WeeklySummary{Enabled: false, Day: time.Friday, Hour: 0, PollInterval: time.Minute}
	if cfg.WeeklySummary != wantSummary {
		t.Errorf("WeeklySummary = %+v, want %+v", cfg.WeeklySummary, wantSummary)
	}
	s3 := cfg.Storage.S3
	if cfg.Storage.Backend != StorageS3 || s3.Endpoint == nil || s3.Endpoint.String() != "http://minio:9000" ||
		s3.Bucket != "tracelet" || s3.Region != "eu-west-1" || s3.AccessKeyID != "key" ||
		s3.SecretAccessKey != "secret" || !s3.PathStyle ||
		cfg.Storage.CheckTimeout != 5*time.Second {
		t.Errorf("Storage = %+v", cfg.Storage)
	}
	if cfg.SourceMaps != (SourceMaps{
		MaxBundleSize: 64 << 20, MaxFiles: 100, MaxFileSize: 8 << 20, Retention: 720 * time.Hour,
		UploadExpiry: 2 * time.Hour, CacheSize: 32 << 20, LookupTTL: 5 * time.Second,
	}) {
		t.Errorf("SourceMaps = %+v", cfg.SourceMaps)
	}
	if want := (Errors{RetentionDays: 14, MaxEventsPerIssue: 500}); cfg.Errors != want {
		t.Errorf("Errors = %+v, want %+v", cfg.Errors, want)
	}
	if want := (Retention{Interval: 15 * time.Minute}); cfg.Retention != want {
		t.Errorf("Retention = %+v, want %+v", cfg.Retention, want)
	}
	if want := (Traces{RetentionDays: 7, MaxSpans: 200, MaxExportSpans: 300, RateLimit: &RateLimit{Count: 10000, Window: time.Minute}}); !reflect.DeepEqual(cfg.Traces, want) {
		t.Errorf("Traces = %+v, want %+v", cfg.Traces, want)
	}
	if o := cfg.OTLP; o.GRPCEnabled || o.GRPCAddr() != "127.0.0.1:14317" {
		t.Errorf("OTLP = %+v", o)
	}
	if got := cfg.IngestGRPCURL.String(); got != "http://ingest.example.com:14317" {
		t.Errorf("IngestGRPCURL = %q", got)
	}
	if want := (Logs{RetentionDays: 3, MaxBodySize: 2 << 10, MaxAttributes: 16, MaxExportRecords: 400, RateLimit: &RateLimit{Count: 500, Window: time.Hour}}); !reflect.DeepEqual(cfg.Logs, want) {
		t.Errorf("Logs = %+v, want %+v", cfg.Logs, want)
	}
	if want := (ReleaseHealth{SessionTTL: 6 * time.Hour}); cfg.ReleaseHealth != want {
		t.Errorf("ReleaseHealth = %+v, want %+v", cfg.ReleaseHealth, want)
	}
	if want := (Crons{CheckInterval: 10 * time.Second, MaxPerProject: 20}); cfg.Crons != want {
		t.Errorf("Crons = %+v, want %+v", cfg.Crons, want)
	}
	if want := (ServerLog{Level: slog.LevelDebug, Format: LogFormatJSON}); cfg.ServerLog != want {
		t.Errorf("ServerLog = %+v, want %+v", cfg.ServerLog, want)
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
	if cfg.Database.URL != "sqlite:///data/tracelet.db" {
		t.Errorf("Database.URL = %q", cfg.Database.URL)
	}
}

func TestLoadIngestGRPCURL(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{"TRACELET_INGEST_GRPC_URL": "https://ingest.example.com"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.IngestGRPCURL.String(); got != "https://ingest.example.com" {
		t.Errorf("IngestGRPCURL = %q", got)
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
		"relative public url":        {map[string]string{"TRACELET_PUBLIC_URL": "localhost:8000"}, "TRACELET_PUBLIC_URL"},
		"ftp public url":             {map[string]string{"TRACELET_PUBLIC_URL": "ftp://x"}, "TRACELET_PUBLIC_URL"},
		"query in public url":        {map[string]string{"TRACELET_PUBLIC_URL": "https://x?a=b"}, "TRACELET_PUBLIC_URL"},
		"relative ingest url":        {map[string]string{"TRACELET_INGEST_URL": "ingest.example.com"}, "TRACELET_INGEST_URL"},
		"bad log level":              {map[string]string{"TRACELET_SERVER_LOG_LEVEL": "loud"}, "TRACELET_SERVER_LOG_LEVEL"},
		"bad log format":             {map[string]string{"TRACELET_SERVER_LOG_FORMAT": "xml"}, "TRACELET_SERVER_LOG_FORMAT"},
		"non-numeric port":           {map[string]string{"TRACELET_HTTP_PORT": "http"}, "TRACELET_HTTP_PORT"},
		"port out of range":          {map[string]string{"TRACELET_HTTP_PORT": "70000"}, "TRACELET_HTTP_PORT"},
		"zero max conns":             {map[string]string{"TRACELET_DATABASE_MAX_OPEN_CONNS": "0"}, "TRACELET_DATABASE_MAX_OPEN_CONNS"},
		"bad smtp from":              {map[string]string{"TRACELET_SMTP_FROM": "not an address"}, "TRACELET_SMTP_FROM"},
		"bad smtp security":          {map[string]string{"TRACELET_SMTP_SECURITY": "ssl"}, "TRACELET_SMTP_SECURITY"},
		"bad summary day":            {map[string]string{"TRACELET_WEEKLY_SUMMARY_DAY": "mon"}, "TRACELET_WEEKLY_SUMMARY_DAY"},
		"bad summary hour":           {map[string]string{"TRACELET_WEEKLY_SUMMARY_HOUR": "24"}, "TRACELET_WEEKLY_SUMMARY_HOUR"},
		"zero login attempts":        {map[string]string{"TRACELET_LOGIN_MAX_ATTEMPTS": "0"}, "TRACELET_LOGIN_MAX_ATTEMPTS"},
		"negative session ttl":       {map[string]string{"TRACELET_LOGIN_SESSION_TTL": "-1h"}, "TRACELET_LOGIN_SESSION_TTL"},
		"bad bool":                   {map[string]string{"TRACELET_WEB_ENABLED": "maybe"}, "TRACELET_WEB_ENABLED"},
		"bad duration":               {map[string]string{"TRACELET_SHUTDOWN_TIMEOUT": "soon"}, "TRACELET_SHUTDOWN_TIMEOUT"},
		"zero duration":              {map[string]string{"TRACELET_HTTP_IDLE_TIMEOUT": "0s"}, "TRACELET_HTTP_IDLE_TIMEOUT"},
		"bad size unit":              {map[string]string{"TRACELET_INGEST_MAX_EVENT_SIZE": "1TB"}, "TRACELET_INGEST_MAX_EVENT_SIZE"},
		"zero size":                  {map[string]string{"TRACELET_INGEST_MAX_EVENT_SIZE": "0MiB"}, "TRACELET_INGEST_MAX_EVENT_SIZE"},
		"fractional size":            {map[string]string{"TRACELET_INGEST_MAX_EVENT_SIZE": "1.5MiB"}, "TRACELET_INGEST_MAX_EVENT_SIZE"},
		"overflowing size":           {map[string]string{"TRACELET_INGEST_MAX_EVENT_SIZE": "9999999999GiB"}, "TRACELET_INGEST_MAX_EVENT_SIZE"},
		"zero batch size":            {map[string]string{"TRACELET_INGEST_BATCH_SIZE": "0"}, "TRACELET_INGEST_BATCH_SIZE"},
		"rate limit without window":  {map[string]string{"TRACELET_TRACES_RATE_LIMIT": "100"}, "TRACELET_TRACES_RATE_LIMIT"},
		"rate limit of zero":         {map[string]string{"TRACELET_LOGS_RATE_LIMIT": "0/1m"}, "TRACELET_LOGS_RATE_LIMIT"},
		"rate limit window too long": {map[string]string{"TRACELET_LOGS_RATE_LIMIT": "10/2d"}, "TRACELET_LOGS_RATE_LIMIT"},
		"fractional days":            {map[string]string{"TRACELET_PROCESSING_FAILED_RETENTION": "1.5d"}, "TRACELET_PROCESSING_FAILED_RETENTION"},
		"zero days":                  {map[string]string{"TRACELET_PROCESSING_FAILED_RETENTION": "0d"}, "TRACELET_PROCESSING_FAILED_RETENTION"},
		"overflowing days":           {map[string]string{"TRACELET_PROCESSING_FAILED_RETENTION": "999999999d"}, "TRACELET_PROCESSING_FAILED_RETENTION"},
		"zero retention days":        {map[string]string{"TRACELET_ERRORS_RETENTION_DAYS": "0"}, "TRACELET_ERRORS_RETENTION_DAYS"},
		"zero tag values":            {map[string]string{"TRACELET_PROCESSING_MAX_TAG_VALUES": "0"}, "TRACELET_PROCESSING_MAX_TAG_VALUES"},
		"below unlimited":            {map[string]string{"TRACELET_PROCESSING_MAX_TAG_VALUES": "-2"}, "TRACELET_PROCESSING_MAX_TAG_VALUES"},
		"bad storage backend":        {map[string]string{"TRACELET_STORAGE_BACKEND": "disk"}, "TRACELET_STORAGE_BACKEND"},
		"s3 without bucket":          {map[string]string{"TRACELET_STORAGE_BACKEND": "s3"}, "TRACELET_STORAGE_S3_BUCKET"},
		"relative s3 endpoint":       {map[string]string{"TRACELET_STORAGE_S3_ENDPOINT": "minio:9000"}, "TRACELET_STORAGE_S3_ENDPOINT"},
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
		"TRACELET_SERVER_LOG_LEVEL":  "loud",
		"TRACELET_SERVER_LOG_FORMAT": "xml",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, key := range []string{"TRACELET_SERVER_LOG_LEVEL", "TRACELET_SERVER_LOG_FORMAT"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error %q does not mention %s", err, key)
		}
	}
}

func TestSizeUnits(t *testing.T) {
	tests := map[string]int64{
		"1":       1,
		"2b":      2,
		"3 KiB":   3 << 10,
		"4kb":     4000,
		"5MiB":    5 << 20,
		"6 MB":    6_000_000,
		"7GiB":    7 << 30,
		"8gb":     8_000_000_000,
		" 9MiB  ": 9 << 20,
	}
	for in, want := range tests {
		l := loader{getenv: envFrom(map[string]string{"SIZE": in})}
		if got := l.size("SIZE", 0); got != want || len(l.errs) > 0 {
			t.Errorf("size(%q) = %d, %v; want %d", in, got, l.errs, want)
		}
	}
}

func TestLoadUnlimited(t *testing.T) {
	cfg, err := Load(envFrom(map[string]string{"TRACELET_PROCESSING_MAX_TAG_VALUES": "-1"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Processing.MaxTagValues != Unlimited {
		t.Errorf("MaxTagValues = %d", cfg.Processing.MaxTagValues)
	}
}
