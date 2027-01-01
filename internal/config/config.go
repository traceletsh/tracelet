package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/mail"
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
	IngestURL *url.URL
	// IngestGRPCURL is where setup guides send OTLP over gRPC. It differs from the gRPC port's
	// address when a proxy is in front.
	IngestGRPCURL *url.URL
	DataDir       string
	Database      Database
	Auth          Auth
	Ingest        Ingest
	Processing    Processing
	Alerts        Alerts
	SMTP          SMTP
	// WeeklySummary is the email that tells each member how their projects did last week.
	WeeklySummary WeeklySummary
	Errors        Errors
	Retention     Retention
	Issues        Issues
	Traces        Traces
	OTLP          OTLP
	Logs          Logs
	Crons         Crons
	Uptime        Uptime
	ReleaseHealth ReleaseHealth
	Storage       Storage
	SourceMaps    SourceMaps
	ServerLog     ServerLog
	WebEnabled    bool
}

type HTTP struct {
	Host              string
	Port              int
	ReadHeaderTimeout time.Duration
	// ReadTimeout bounds reading a whole request, so a body sent slowly cannot hold its
	// connection and memory indefinitely.
	ReadTimeout        time.Duration
	IdleTimeout        time.Duration
	ShutdownTimeout    time.Duration
	HealthcheckTimeout time.Duration
}

type Database struct {
	URL             string
	MaxOpenConns    int
	ConnMaxLifetime time.Duration
	ConnectTimeout  time.Duration
	BusyTimeout     time.Duration
	AutoMigrate     bool
}

type Auth struct {
	LoginSessionTTL   time.Duration
	SignupEnabled     bool
	PasswordMinLength int
	LoginMaxAttempts  int
	LoginWindow       time.Duration
	InviteTTL         time.Duration
	// LoginMaxConcurrentHashes bounds the password hashes computed at once, each taking the
	// memory argon2 is set to use.
	LoginMaxConcurrentHashes int
}

// Ingest tunes event intake. Accepted events are handed to a single writer that commits them in
// batches (group commit); a request is answered once its batch is committed.
type Ingest struct {
	MaxCompressedSize   int64
	MaxDecompressedSize int64
	// MaxConcurrentRequests bounds the SDK requests handled at once, each holding up to
	// MaxDecompressedSize of body; the others are told to retry.
	MaxConcurrentRequests int
	// ReservedErrorRequests of those slots are kept for requests with errors: spans and logs
	// never take them, so a flood of telemetry cannot crowd errors out.
	ReservedErrorRequests int
	MaxEventSize          int64
	BatchWindow           time.Duration
	BatchSize             int
	// Buffer is how many requests may wait for the writer; beyond it SDKs are told to retry later.
	Buffer        int
	CommitTimeout time.Duration
	KeyCacheTTL   time.Duration
}

// Processing tunes the workers that turn queued events into issues.
type Processing struct {
	Workers   int
	BatchSize int
	// PollInterval is how often idle workers look for work; new events also wake them at once.
	PollInterval time.Duration
	// Lease is how long a claimed batch stays reserved; a worker that dies holding one is
	// replaced after it.
	Lease time.Duration
	// MaxAttempts is how often an event is tried before it is set aside as failed.
	MaxAttempts int
	// RetryDelay is the wait before the first retry; it doubles with each attempt.
	RetryDelay      time.Duration
	FailedRetention time.Duration
	// Event timestamps further ahead of the receive time than MaxClockSkew, or older than
	// MaxEventAge, come from a wrong clock; the receive time is used instead.
	MaxClockSkew time.Duration
	MaxEventAge  time.Duration
	// MaxTagValues bounds the distinct values each issue keeps per tag key; Unlimited lifts it.
	MaxTagValues int
}

// Issues tunes how issues change state over time.
type Issues struct {
	// SnoozeInterval is how often issues ignored until a time are checked; they come back
	// within it of that time.
	SnoozeInterval time.Duration
}

// ServerLog is Tracelet's own log output.
type ServerLog struct {
	Level  slog.Level
	Format LogFormat
}

// Alerts tunes how alerts are sent to their channels.
type Alerts struct {
	BatchSize int
	// PollInterval is how often the sender looks for alerts; new ones also wake it at once.
	PollInterval time.Duration
	// Lease is how long a claimed batch stays reserved; it must outlast sending the batch.
	Lease time.Duration
	// Timeout bounds one request to a channel.
	Timeout     time.Duration
	MaxAttempts int
	// RetryDelay is the wait before the first retry; it doubles with each attempt.
	RetryDelay time.Duration
	// Retention is how long sent and failed alerts are kept to show how a channel is doing.
	Retention time.Duration
	// SpikeCooldown is how long a spike rule stays quiet about an issue after alerting on it.
	SpikeCooldown time.Duration
	// AllowPrivateNetworks lets channels point at loopback and private addresses, such as a
	// chat server on the same network. Off by default: anyone who can add a channel could
	// otherwise reach services that are only meant to be reachable from inside.
	AllowPrivateNetworks bool
}

// WeeklySummary schedules the weekly summary email. It goes out once a week at Hour on Day,
// in UTC, and needs SMTP.
type WeeklySummary struct {
	Enabled bool
	Day     time.Weekday
	Hour    int
	// PollInterval is how often the server checks whether a summary is due or needs a retry.
	PollInterval time.Duration
}

type SMTPSecurity string

const (
	SMTPStartTLS SMTPSecurity = "starttls"
	SMTPTLS      SMTPSecurity = "tls"
	SMTPNone     SMTPSecurity = "none"
)

// SMTP is the mail server email alerts go through. Email is off while Host or From is empty.
type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	Security SMTPSecurity
}

func (s SMTP) Enabled() bool { return s.Host != "" && s.From != "" }

type StorageBackend string

const (
	StorageDatabase StorageBackend = "database"
	StorageS3       StorageBackend = "s3"
)

// Storage is where uploaded files such as source maps are kept. The database is the default,
// so a backup of it holds everything; S3 suits large uploads and the cloud.
type Storage struct {
	Backend StorageBackend
	S3      S3
	// CheckTimeout bounds the check at startup that the store can be reached.
	CheckTimeout time.Duration
}

// S3 is any S3-compatible object store. Empty keys fall back to the usual AWS sources: the
// AWS_* environment variables, the shared credentials file and instance or pod roles.
type S3 struct {
	// Endpoint is nil for AWS itself.
	Endpoint        *url.URL
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	// PathStyle addresses the bucket in the path rather than the hostname, as MinIO and most
	// self-hosted stores need.
	PathStyle bool
}

type SourceMaps struct {
	// MaxBundleSize limits one upload, before it is unpacked.
	MaxBundleSize int64
	// MaxFiles and MaxFileSize limit the files of one upload, unpacked.
	MaxFiles    int
	MaxFileSize int64
	// Retention is how long a bundle is kept after it was last used to resolve an event, or
	// after its upload if it never was.
	Retention time.Duration
	// UploadExpiry is how long parts of an unfinished upload, and stored files no bundle uses
	// any more, are kept before they are deleted.
	UploadExpiry time.Duration
	// CacheSize bounds the parsed source maps kept in memory, by the size of their files.
	CacheSize int64
	// LookupTTL is how long which source map a file has is remembered, and so how long a new
	// upload can take to apply to events.
	LookupTTL time.Duration
}

// Traces tunes how spans are kept.
type Traces struct {
	// RetentionDays is the default for organizations that do not set their own.
	RetentionDays int
	// MaxSpans bounds the spans kept of one transaction, or of one batch of spans, from an SDK.
	MaxSpans int
	// MaxExportSpans bounds the spans kept of one OTLP export, which a collector may fill with
	// many services' spans.
	MaxExportSpans int
	// RateLimit is the spans a client key may send, for keys that do not set their own; nil
	// means unlimited.
	RateLimit *RateLimit
}

// OTLP tunes the OpenTelemetry endpoint. OTLP/HTTP shares the HTTP port; OTLP/gRPC has a port
// of its own.
type OTLP struct {
	GRPCEnabled bool
	GRPCHost    string
	GRPCPort    int
}

func (o OTLP) GRPCAddr() string {
	return net.JoinHostPort(o.GRPCHost, strconv.Itoa(o.GRPCPort))
}

// Logs tunes how log records are kept.
type Logs struct {
	// RetentionDays is the default for organizations that do not set their own.
	RetentionDays int
	// MaxBodySize bounds a record's message; longer ones are cut.
	MaxBodySize int64
	// MaxAttributes bounds the attributes kept of one record.
	MaxAttributes int
	// MaxExportRecords bounds the records kept of one OTLP export.
	MaxExportRecords int
	// RateLimit is the records a client key may send, for keys that do not set their own; nil
	// means unlimited.
	RateLimit *RateLimit
}

// RateLimit is a number of items per window of time.
type RateLimit struct {
	Count  int
	Window time.Duration
}

// ReleaseHealth tunes release health.
type ReleaseHealth struct {
	// SessionTTL is how long a session is remembered after its last report, so its updates
	// count once. A report after that counts as a new session.
	SessionTTL time.Duration
}

// Crons tunes cron monitoring.
type Crons struct {
	// CheckInterval is how often missed runs and runs past their maximum runtime are looked for.
	CheckInterval time.Duration
	// MaxPerProject bounds the monitors check-ins can create in one project, against a job
	// that sends a new slug every run.
	MaxPerProject int
}

// Uptime tunes uptime checks.
type Uptime struct {
	// Workers is how many checks may be requesting their URL at once.
	Workers int
	// PollInterval is how often due checks are looked for.
	PollInterval  time.Duration
	MaxPerProject int
	RetentionDays int
	// CertWarningDays is how many days before an https URL's certificate expires its check
	// warns about it.
	CertWarningDays int
	// AllowPrivateNetworks lets checks request loopback and private addresses.
	AllowPrivateNetworks bool
}

// Errors decides how long error events are kept.
type Errors struct {
	// RetentionDays is the default for organizations that do not set their own.
	RetentionDays     int
	MaxEventsPerIssue int
}

// Retention is how often data past its retention is deleted.
type Retention struct {
	Interval time.Duration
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
			ReadTimeout:        l.duration("TRACELET_HTTP_READ_TIMEOUT", 2*time.Minute),
			IdleTimeout:        l.duration("TRACELET_HTTP_IDLE_TIMEOUT", 120*time.Second),
			ShutdownTimeout:    l.duration("TRACELET_SHUTDOWN_TIMEOUT", 15*time.Second),
			HealthcheckTimeout: l.duration("TRACELET_HEALTHCHECK_TIMEOUT", 5*time.Second),
		},
		DataDir: l.string("TRACELET_DATA_DIR", "./data"),
		ServerLog: ServerLog{
			Level:  l.logLevel("TRACELET_SERVER_LOG_LEVEL", slog.LevelInfo),
			Format: l.logFormat("TRACELET_SERVER_LOG_FORMAT", LogFormatText),
		},
		WebEnabled: l.bool("TRACELET_WEB_ENABLED", true),
	}
	cfg.PublicURL = l.publicURL("TRACELET_PUBLIC_URL", "http://localhost:"+strconv.Itoa(cfg.HTTP.Port))
	if cfg.PublicURL != nil {
		cfg.IngestURL = l.publicURL("TRACELET_INGEST_URL", cfg.PublicURL.String())
	}
	cfg.Database = Database{
		URL: l.string("TRACELET_DATABASE_URL",
			"sqlite://"+filepath.ToSlash(filepath.Join(cfg.DataDir, "tracelet.db"))),
		MaxOpenConns:    l.positiveInt("TRACELET_DATABASE_MAX_OPEN_CONNS", 10),
		ConnMaxLifetime: l.duration("TRACELET_DATABASE_CONN_MAX_LIFETIME", 30*time.Minute),
		ConnectTimeout:  l.duration("TRACELET_DATABASE_CONNECT_TIMEOUT", 10*time.Second),
		BusyTimeout:     l.duration("TRACELET_DATABASE_BUSY_TIMEOUT", 5*time.Second),
		AutoMigrate:     l.bool("TRACELET_DATABASE_AUTO_MIGRATE", true),
	}
	cfg.Auth = Auth{
		LoginSessionTTL:          l.duration("TRACELET_LOGIN_SESSION_TTL", 30*24*time.Hour),
		SignupEnabled:            l.bool("TRACELET_SIGNUP_ENABLED", false),
		PasswordMinLength:        l.positiveInt("TRACELET_PASSWORD_MIN_LENGTH", 8),
		LoginMaxAttempts:         l.positiveInt("TRACELET_LOGIN_MAX_ATTEMPTS", 10),
		LoginWindow:              l.duration("TRACELET_LOGIN_WINDOW", 15*time.Minute),
		InviteTTL:                l.duration("TRACELET_INVITE_TTL", 7*24*time.Hour),
		LoginMaxConcurrentHashes: l.positiveInt("TRACELET_LOGIN_MAX_CONCURRENT_HASHES", 4),
	}
	cfg.Ingest = Ingest{
		MaxCompressedSize:     l.size("TRACELET_INGEST_MAX_COMPRESSED_SIZE", 20*mib),
		MaxDecompressedSize:   l.size("TRACELET_INGEST_MAX_DECOMPRESSED_SIZE", 100*mib),
		MaxConcurrentRequests: l.positiveInt("TRACELET_INGEST_MAX_CONCURRENT_REQUESTS", 32),
		ReservedErrorRequests: l.positiveInt("TRACELET_INGEST_RESERVED_ERROR_REQUESTS", 8),
		MaxEventSize:          l.size("TRACELET_INGEST_MAX_EVENT_SIZE", 1*mib),
		BatchWindow:           l.duration("TRACELET_INGEST_BATCH_WINDOW", 10*time.Millisecond),
		BatchSize:             l.positiveInt("TRACELET_INGEST_BATCH_SIZE", 500),
		Buffer:                l.positiveInt("TRACELET_INGEST_BUFFER", 10000),
		CommitTimeout:         l.duration("TRACELET_INGEST_COMMIT_TIMEOUT", 10*time.Second),
		KeyCacheTTL:           l.duration("TRACELET_INGEST_KEY_CACHE_TTL", 30*time.Second),
	}
	cfg.Processing = Processing{
		Workers:         l.positiveInt("TRACELET_PROCESSING_WORKERS", 1),
		BatchSize:       l.positiveInt("TRACELET_PROCESSING_BATCH_SIZE", 1000),
		PollInterval:    l.duration("TRACELET_PROCESSING_POLL_INTERVAL", time.Second),
		Lease:           l.duration("TRACELET_PROCESSING_LEASE", 5*time.Minute),
		MaxAttempts:     l.positiveInt("TRACELET_PROCESSING_MAX_ATTEMPTS", 5),
		RetryDelay:      l.duration("TRACELET_PROCESSING_RETRY_DELAY", 10*time.Second),
		FailedRetention: l.duration("TRACELET_PROCESSING_FAILED_RETENTION", 7*day),
		MaxClockSkew:    l.duration("TRACELET_PROCESSING_MAX_CLOCK_SKEW", time.Minute),
		MaxEventAge:     l.duration("TRACELET_PROCESSING_MAX_EVENT_AGE", 30*day),
		MaxTagValues:    l.limit("TRACELET_PROCESSING_MAX_TAG_VALUES", 1000),
	}
	cfg.Issues = Issues{SnoozeInterval: l.duration("TRACELET_ISSUES_SNOOZE_INTERVAL", time.Minute)}
	cfg.Alerts = Alerts{
		BatchSize:            l.positiveInt("TRACELET_ALERTS_BATCH_SIZE", 20),
		PollInterval:         l.duration("TRACELET_ALERTS_POLL_INTERVAL", 10*time.Second),
		Lease:                l.duration("TRACELET_ALERTS_LEASE", 5*time.Minute),
		Timeout:              l.duration("TRACELET_ALERTS_TIMEOUT", 10*time.Second),
		MaxAttempts:          l.positiveInt("TRACELET_ALERTS_MAX_ATTEMPTS", 8),
		RetryDelay:           l.duration("TRACELET_ALERTS_RETRY_DELAY", 30*time.Second),
		Retention:            l.duration("TRACELET_ALERTS_RETENTION", 30*day),
		SpikeCooldown:        l.duration("TRACELET_ALERTS_SPIKE_COOLDOWN", time.Hour),
		AllowPrivateNetworks: l.bool("TRACELET_ALERTS_ALLOW_PRIVATE_NETWORKS", false),
	}
	cfg.SMTP = SMTP{
		Host:     l.string("TRACELET_SMTP_HOST", ""),
		Port:     l.port("TRACELET_SMTP_PORT", 587),
		Username: l.string("TRACELET_SMTP_USERNAME", ""),
		Password: l.string("TRACELET_SMTP_PASSWORD", ""),
		From:     l.email("TRACELET_SMTP_FROM"),
		Security: l.smtpSecurity("TRACELET_SMTP_SECURITY", SMTPStartTLS),
	}
	cfg.WeeklySummary = WeeklySummary{
		Enabled:      l.bool("TRACELET_WEEKLY_SUMMARY_ENABLED", true),
		Day:          l.weekday("TRACELET_WEEKLY_SUMMARY_DAY", time.Monday),
		Hour:         l.hour("TRACELET_WEEKLY_SUMMARY_HOUR", 9),
		PollInterval: l.duration("TRACELET_WEEKLY_SUMMARY_POLL_INTERVAL", 5*time.Minute),
	}
	cfg.Storage = Storage{
		Backend: l.storageBackend("TRACELET_STORAGE_BACKEND", StorageDatabase),
		S3: S3{
			Endpoint:        l.optionalURL("TRACELET_STORAGE_S3_ENDPOINT"),
			Bucket:          l.string("TRACELET_STORAGE_S3_BUCKET", ""),
			Region:          l.string("TRACELET_STORAGE_S3_REGION", ""),
			AccessKeyID:     l.string("TRACELET_STORAGE_S3_ACCESS_KEY_ID", ""),
			SecretAccessKey: l.string("TRACELET_STORAGE_S3_SECRET_ACCESS_KEY", ""),
			PathStyle:       l.bool("TRACELET_STORAGE_S3_PATH_STYLE", false),
		},
		CheckTimeout: l.duration("TRACELET_STORAGE_CHECK_TIMEOUT", 30*time.Second),
	}
	if cfg.Storage.Backend == StorageS3 && cfg.Storage.S3.Bucket == "" {
		l.fail("TRACELET_STORAGE_S3_BUCKET", errors.New("is required when TRACELET_STORAGE_BACKEND is s3"))
	}
	cfg.SourceMaps = SourceMaps{
		MaxBundleSize: l.size("TRACELET_SOURCEMAPS_MAX_BUNDLE_SIZE", 256<<20),
		MaxFiles:      l.positiveInt("TRACELET_SOURCEMAPS_MAX_FILES", 10000),
		MaxFileSize:   l.size("TRACELET_SOURCEMAPS_MAX_FILE_SIZE", 128<<20),
		Retention:     l.duration("TRACELET_SOURCEMAPS_RETENTION", 90*day),
		UploadExpiry:  l.duration("TRACELET_SOURCEMAPS_UPLOAD_EXPIRY", day),
		CacheSize:     l.size("TRACELET_SOURCEMAPS_CACHE_SIZE", 256<<20),
		LookupTTL:     l.duration("TRACELET_SOURCEMAPS_LOOKUP_TTL", time.Minute),
	}
	cfg.Errors = Errors{
		RetentionDays:     l.positiveInt("TRACELET_ERRORS_RETENTION_DAYS", 90),
		MaxEventsPerIssue: l.positiveInt("TRACELET_ERRORS_MAX_EVENTS_PER_ISSUE", 10000),
	}
	cfg.Retention = Retention{
		Interval: l.duration("TRACELET_RETENTION_INTERVAL", time.Hour),
	}

	cfg.Traces = Traces{
		RetentionDays:  l.positiveInt("TRACELET_TRACES_RETENTION_DAYS", 30),
		MaxSpans:       l.positiveInt("TRACELET_TRACES_MAX_SPANS", 1000),
		MaxExportSpans: l.positiveInt("TRACELET_TRACES_MAX_EXPORT_SPANS", 10000),
		RateLimit:      l.rateLimit("TRACELET_TRACES_RATE_LIMIT"),
	}

	cfg.OTLP = OTLP{
		GRPCEnabled: l.bool("TRACELET_OTLP_GRPC_ENABLED", true),
		GRPCHost:    l.string("TRACELET_OTLP_GRPC_HOST", cfg.HTTP.Host),
		GRPCPort:    l.port("TRACELET_OTLP_GRPC_PORT", 4317),
	}
	if cfg.IngestURL != nil {
		// The port serves gRPC without TLS; a proxy that adds it is set with the URL.
		def := url.URL{Scheme: "http", Host: net.JoinHostPort(cfg.IngestURL.Hostname(), strconv.Itoa(cfg.OTLP.GRPCPort))}
		cfg.IngestGRPCURL = l.publicURL("TRACELET_INGEST_GRPC_URL", def.String())
	}

	cfg.Logs = Logs{
		RetentionDays:    l.positiveInt("TRACELET_LOGS_RETENTION_DAYS", 14),
		MaxBodySize:      l.size("TRACELET_LOGS_MAX_BODY_SIZE", 8*kib),
		MaxAttributes:    l.positiveInt("TRACELET_LOGS_MAX_ATTRIBUTES", 128),
		MaxExportRecords: l.positiveInt("TRACELET_LOGS_MAX_EXPORT_RECORDS", 10000),
		RateLimit:        l.rateLimit("TRACELET_LOGS_RATE_LIMIT"),
	}

	cfg.ReleaseHealth = ReleaseHealth{SessionTTL: l.duration("TRACELET_RELEASE_HEALTH_SESSION_TTL", 24*time.Hour)}
	cfg.Crons = Crons{
		CheckInterval: l.duration("TRACELET_CRONS_CHECK_INTERVAL", 30*time.Second),
		MaxPerProject: l.positiveInt("TRACELET_CRONS_MAX_PER_PROJECT", 100),
	}

	cfg.Uptime = Uptime{
		Workers:              l.positiveInt("TRACELET_UPTIME_WORKERS", 10),
		PollInterval:         l.duration("TRACELET_UPTIME_POLL_INTERVAL", time.Second),
		MaxPerProject:        l.positiveInt("TRACELET_UPTIME_MAX_PER_PROJECT", 50),
		RetentionDays:        l.positiveInt("TRACELET_UPTIME_RETENTION_DAYS", 30),
		CertWarningDays:      l.positiveInt("TRACELET_UPTIME_CERT_WARNING_DAYS", 14),
		AllowPrivateNetworks: l.bool("TRACELET_UPTIME_ALLOW_PRIVATE_NETWORKS", false),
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

// Unlimited is the value of a limit that does not apply.
const Unlimited = -1

// limit reads a positive bound, or -1 for none.
func (l *loader) limit(key string, def int) int {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || (n < 1 && n != Unlimited) {
		l.fail(key, fmt.Errorf("must be a positive integer, or -1 for no limit, got %q", v))
		return def
	}
	return n
}

// rateLimit reads COUNT/WINDOW, such as 10000/1m. Unset means no limit.
func (l *loader) rateLimit(key string) *RateLimit {
	v, ok := l.lookup(key)
	if !ok || v == "" {
		return nil
	}
	count, window, _ := strings.Cut(v, "/")
	n, err := strconv.Atoi(count)
	d, derr := parseDuration(window)
	if err != nil || n < 1 || derr != nil || d < time.Second || d > 24*time.Hour {
		l.fail(key, fmt.Errorf("must be a count and a window of 1s to 24h, like 10000/1m, got %q", v))
		return nil
	}
	return &RateLimit{Count: n, Window: d}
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

const day = 24 * time.Hour

// duration reads a Go duration such as 90s or 1h30m, or a whole number of days such as 7d.
func (l *loader) duration(key string, def time.Duration) time.Duration {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	d, err := parseDuration(v)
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

func parseDuration(v string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(v, "d"); ok {
		n, err := strconv.ParseInt(days, 10, 64)
		if err != nil || n < 0 || n > math.MaxInt64/int64(day) {
			return 0, fmt.Errorf("invalid duration %q", v)
		}
		return time.Duration(n) * day, nil
	}
	return time.ParseDuration(v)
}

const (
	kib = 1 << 10
	mib = 1 << 20
	gib = 1 << 30
)

var sizeUnits = []struct {
	suffix string
	bytes  int64
}{
	// Longest suffixes first, so "MiB" is not read as "B".
	{"kib", kib}, {"mib", mib}, {"gib", gib},
	{"kb", 1e3}, {"mb", 1e6}, {"gb", 1e9},
	{"b", 1},
}

// size reads a byte count such as 1048576, 512KiB, 20MiB or 1GB.
func (l *loader) size(key string, def int64) int64 {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	num, unit := strings.ToLower(v), int64(1)
	for _, u := range sizeUnits {
		if n, found := strings.CutSuffix(num, u.suffix); found {
			num, unit = strings.TrimSpace(n), u.bytes
			break
		}
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil || n < 1 || n > math.MaxInt64/unit {
		l.fail(key, fmt.Errorf("must be a positive size like 1048576, 512KiB or 20MiB, got %q", v))
		return def
	}
	return n * unit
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

// email reads an address such as alerts@example.com or "Tracelet <alerts@example.com>".
func (l *loader) email(key string) string {
	v, ok := l.lookup(key)
	if !ok {
		return ""
	}
	if _, err := mail.ParseAddress(v); err != nil {
		l.fail(key, fmt.Errorf("must be an email address, got %q", v))
		return ""
	}
	return v
}

func (l *loader) smtpSecurity(key string, def SMTPSecurity) SMTPSecurity {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	switch s := SMTPSecurity(strings.ToLower(v)); s {
	case SMTPStartTLS, SMTPTLS, SMTPNone:
		return s
	default:
		l.fail(key, fmt.Errorf("must be %q, %q or %q, got %q", SMTPStartTLS, SMTPTLS, SMTPNone, v))
		return def
	}
}

func (l *loader) weekday(key string, def time.Weekday) time.Weekday {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		if strings.EqualFold(v, d.String()) {
			return d
		}
	}
	l.fail(key, fmt.Errorf("must be a day of the week such as monday, got %q", v))
	return def
}

func (l *loader) hour(key string, def int) int {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	h, err := strconv.Atoi(v)
	if err != nil || h < 0 || h > 23 {
		l.fail(key, fmt.Errorf("must be an hour from 0 to 23, got %q", v))
		return def
	}
	return h
}

func (l *loader) storageBackend(key string, def StorageBackend) StorageBackend {
	v, ok := l.lookup(key)
	if !ok {
		return def
	}
	switch b := StorageBackend(strings.ToLower(v)); b {
	case StorageDatabase, StorageS3:
		return b
	default:
		l.fail(key, fmt.Errorf("must be %q or %q, got %q", StorageDatabase, StorageS3, v))
		return def
	}
}

// optionalURL is nil when the variable is unset.
func (l *loader) optionalURL(key string) *url.URL {
	if _, ok := l.lookup(key); !ok {
		return nil
	}
	return l.publicURL(key, "")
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
