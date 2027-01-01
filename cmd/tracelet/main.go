package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/traceletsh/tracelet/internal/api"
	"github.com/traceletsh/tracelet/internal/artifact"
	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/blob"
	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/digest"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/ingest/otlp"
	"github.com/traceletsh/tracelet/internal/ingest/sentry"
	"github.com/traceletsh/tracelet/internal/logging"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/notify"
	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/sentryapi"
	"github.com/traceletsh/tracelet/internal/server"
	"github.com/traceletsh/tracelet/internal/sourcemap"
	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
	"github.com/traceletsh/tracelet/internal/version"
	"github.com/traceletsh/tracelet/internal/webui"
	"github.com/traceletsh/tracelet/web"
)

const usage = `Usage: tracelet <command>

Commands:
  serve         Run the Tracelet server (default)
  migrate       Apply pending database migrations
  createadmin   Create a superuser: createadmin --email EMAIL --name NAME (password from prompt or stdin)
  resetpassword Set a user's password and end their sessions: resetpassword EMAIL
  healthcheck   Exit 0 if the local server's /healthz responds OK (for container health checks)
  version       Print version information
  help          Show this help
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "tracelet:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("unknown command")

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}

	switch cmd {
	case "serve":
		return serve(ctx, stderr, getenv)
	case "migrate":
		return migrate(ctx, stdout, getenv)
	case "createadmin":
		return createAdmin(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "resetpassword":
		return resetPassword(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "healthcheck":
		return healthcheck(ctx, getenv)
	case "version", "--version", "-v":
		_, err := fmt.Fprintln(stdout, version.String())
		return err
	case "help", "--help", "-h":
		_, err := fmt.Fprint(stdout, usage)
		return err
	default:
		fmt.Fprint(stderr, usage)
		return fmt.Errorf("%w %q", errUsage, cmd)
	}
}

func serve(ctx context.Context, logOut io.Writer, getenv func(string) string) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}

	logger := logging.New(logOut, cfg.ServerLog.Format, cfg.ServerLog.Level)
	logger.Info("starting tracelet",
		"version", version.Version,
		"commit", version.Commit,
		"public_url", cfg.PublicURL.String(),
		"ingest_url", cfg.IngestURL.String(),
	)

	database, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	if err := prepareSchema(ctx, database, cfg.Database.AutoMigrate, logger); err != nil {
		return err
	}

	blobs, err := openStorage(ctx, cfg.Storage, database)
	if err != nil {
		return err
	}
	logger.Info("storage ready", "backend", string(cfg.Storage.Backend))
	// Uploads are unpacked under the data directory, which is writable even when the root
	// filesystem is not.
	tempDir := filepath.Join(cfg.DataDir, "tmp")
	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		return err
	}

	st := store.New(database)
	// Spans and logs are kept with everything else, behind interfaces a store built for large
	// volumes can replace.
	var (
		traces   store.TraceStore = st
		logStore store.LogStore   = st
	)
	st.SetMaxTagValues(cfg.Processing.MaxTagValues)
	st.SetSpikeCooldown(cfg.Alerts.SpikeCooldown)
	var mailer notify.Mailer
	if cfg.SMTP.Enabled() {
		mailer = &notify.SMTPMailer{Config: cfg.SMTP, Timeout: cfg.Alerts.Timeout}
	}
	sender := notify.New(notify.Options{Store: st, Config: cfg.Alerts, PublicURL: cfg.PublicURL, Logger: logger, Mailer: mailer})
	digester := digest.New(digest.Options{
		Store:    st,
		Decoders: map[string]digest.Decoder{store.KindSentryEvent: sentry.Normalize, store.KindEvent: event.FromQueue},
		Resolver: sourcemap.New(sourcemap.Options{
			Store: st, Blobs: blobs, Logger: logger, CacheSize: cfg.SourceMaps.CacheSize, LookupTTL: cfg.SourceMaps.LookupTTL,
		}),
		Config:       cfg.Processing,
		Logger:       logger,
		AlertsQueued: sender.Notify,
	})
	janitor := &digest.Janitor{
		Store:              st,
		Traces:             traces,
		Logs:               logStore,
		Retention:          cfg.Retention,
		Errors:             cfg.Errors,
		TraceRetentionDays: cfg.Traces.RetentionDays,
		LogRetentionDays:   cfg.Logs.RetentionDays,
		FailedRetention:    cfg.Processing.FailedRetention,
		AlertRetention:     cfg.Alerts.Retention,
		SessionTTL:         cfg.ReleaseHealth.SessionTTL,
		UptimeRetention:    time.Duration(cfg.Uptime.RetentionDays) * 24 * time.Hour,
		SourceMaps: &artifact.Cleaner{
			Store: st, Blobs: blobs, Logger: logger, Retention: cfg.SourceMaps.Retention, Expiry: cfg.SourceMaps.UploadExpiry,
		},
		Logger: logger,
	}
	waker := &digest.Waker{Store: st, Interval: cfg.Issues.SnoozeInterval, Logger: logger}
	background, stopBackground := context.WithCancel(context.WithoutCancel(ctx))
	var workers sync.WaitGroup
	workers.Go(func() { digester.Run(background) })
	workers.Go(func() { janitor.Run(background) })
	workers.Go(func() { waker.Run(background) })
	workers.Go(func() { sender.Run(background) })
	monitors := &digest.Monitors{
		Store: st, Interval: cfg.Crons.CheckInterval, MaxPerProject: cfg.Crons.MaxPerProject,
		Notify: digester.Notify, Logger: logger,
	}
	workers.Go(func() { monitors.Run(background) })
	uptimeChecks := &digest.Uptime{
		Store: st, Checker: uptime.NewChecker(cfg.Uptime.AllowPrivateNetworks), Workers: cfg.Uptime.Workers,
		PollInterval: cfg.Uptime.PollInterval, CertWarning: time.Duration(cfg.Uptime.CertWarningDays) * 24 * time.Hour,
		Notify: digester.Notify, AlertsQueued: sender.Notify, Logger: logger,
	}
	workers.Go(func() { uptimeChecks.Run(background) })
	summaries := notify.NewSummarizer(notify.SummaryOptions{
		Store: st, Config: cfg.WeeklySummary, Alerts: cfg.Alerts, PublicURL: cfg.PublicURL, Logger: logger, Mailer: mailer,
	})
	weeklySummary := cfg.WeeklySummary.Enabled && mailer != nil
	if weeklySummary {
		workers.Go(func() { summaries.Run(background) })
	}
	// Runs after the queue writer has flushed and before the database closes.
	defer func() {
		stopBackground()
		workers.Wait()
	}()

	keys := ingest.NewKeyCache(st.IngestKey, cfg.Ingest.KeyCacheTTL)
	enqueue := func(ctx context.Context, events []store.QueuedEvent) error {
		err := st.EnqueueEvents(ctx, events)
		if err == nil {
			digester.Notify()
		}
		return err
	}
	events := queue.NewWriter(enqueue, queue.Options{
		Window:        cfg.Ingest.BatchWindow,
		BatchSize:     cfg.Ingest.BatchSize,
		Buffer:        cfg.Ingest.Buffer,
		CommitTimeout: cfg.Ingest.CommitTimeout,
		Logger:        logger,
	})
	// Runs before the database closes, after the HTTP server has answered its last request.
	defer events.Close()
	spans := queue.NewWriter(traces.InsertSpans, queue.Options{
		Window:        cfg.Ingest.BatchWindow,
		BatchSize:     cfg.Ingest.BatchSize,
		Buffer:        cfg.Ingest.Buffer,
		CommitTimeout: cfg.Ingest.CommitTimeout,
		Logger:        logger,
	})
	defer spans.Close()
	records := queue.NewWriter(logStore.InsertLogs, queue.Options{
		Window:        cfg.Ingest.BatchWindow,
		BatchSize:     cfg.Ingest.BatchSize,
		Buffer:        cfg.Ingest.Buffer,
		CommitTimeout: cfg.Ingest.CommitTimeout,
		Logger:        logger,
	})
	defer records.Close()

	apiHandler, err := api.New(api.Options{
		Store:         st,
		Traces:        traces,
		Logs:          logStore,
		Auth:          cfg.Auth,
		PublicURL:     cfg.PublicURL,
		IngestURL:     cfg.IngestURL,
		IngestGRPCURL: ingestGRPCURL(cfg),
		Logger:        logger,
		Passwords:     auth.DefaultPasswordParams,
		KeysChanged:   keys.Invalidate,
		Alerts:        sender,
		Email:         cfg.SMTP.Enabled(),
		Summaries:     summaries,
		WeeklySummary: api.WeeklySummary{
			Enabled: weeklySummary, Day: cfg.WeeklySummary.Day, Hour: cfg.WeeklySummary.Hour,
		},
		SourceMapRetention: cfg.SourceMaps.Retention,
		Uptime:             cfg.Uptime,
	})
	if err != nil {
		return err
	}
	sentryAPI := sentryapi.New(sentryapi.Options{
		Store:     st,
		PublicURL: cfg.PublicURL,
		Logger:    logger,
		Artifacts: &artifact.Service{
			Store: st, Blobs: blobs, Logger: logger, TempDir: tempDir, MaxBundleSize: cfg.SourceMaps.MaxBundleSize,
			MaxFiles: cfg.SourceMaps.MaxFiles, MaxFileSize: cfg.SourceMaps.MaxFileSize,
		},
		MaxBundleSize: cfg.SourceMaps.MaxBundleSize,
	})
	// One limiter, so a key's limit counts its errors from every protocol together.
	limiter := ingest.NewRateLimiter()
	gate := ingest.NewGate(cfg.Ingest.MaxConcurrentRequests, cfg.Ingest.ReservedErrorRequests)
	logLimits := logs.Limits{MaxBodySize: int(cfg.Logs.MaxBodySize), MaxAttributes: cfg.Logs.MaxAttributes}
	rateLimits := ingest.DefaultLimits{Spans: rateLimit(cfg.Traces.RateLimit), Logs: rateLimit(cfg.Logs.RateLimit)}
	sentryIngest := sentry.New(sentry.Options{
		Keys:       keys,
		Limiter:    limiter,
		Queue:      events,
		Spans:      spans,
		Limits:     cfg.Ingest,
		MaxSpans:   cfg.Traces.MaxSpans,
		Monitors:   monitors,
		Health:     st,
		Logs:       records,
		LogLimits:  logLimits,
		RateLimits: rateLimits,
		Gate:       gate,
		Logger:     logger,
	})

	otlpIngest := otlp.New(otlp.Options{
		Keys:       keys,
		Limiter:    limiter,
		Queue:      events,
		Spans:      spans,
		Logs:       records,
		Limits:     cfg.Ingest,
		MaxSpans:   cfg.Traces.MaxExportSpans,
		MaxLogs:    cfg.Logs.MaxExportRecords,
		LogLimits:  logLimits,
		RateLimits: rateLimits,
		Gate:       gate,
		Logger:     logger,
	})

	var ui http.Handler
	if cfg.WebEnabled {
		ui = webui.Handler(web.Dist())
	}

	srv := server.New(cfg.HTTP, logger, apiHandler, ui, sentryAPI.Register, sentryIngest.Register, otlpIngest.Register)
	if !cfg.OTLP.GRPCEnabled {
		return srv.Run(ctx)
	}
	// Either server failing stops the other, so the process exits rather than serve half.
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return srv.Run(ctx) })
	g.Go(func() error {
		return otlp.ServeGRPC(ctx, otlpIngest.GRPC(), cfg.OTLP.GRPCAddr(), cfg.HTTP.ShutdownTimeout, logger)
	})
	return g.Wait()
}

// openStorage refuses to start with a store it cannot reach, rather than fail the first upload.
func openStorage(ctx context.Context, cfg config.Storage, d *db.DB) (blob.Store, error) {
	blobs, err := blob.Open(cfg, d)
	if err != nil {
		return nil, fmt.Errorf("storage: %w", err)
	}
	checkCtx, cancel := context.WithTimeout(ctx, cfg.CheckTimeout)
	defer cancel()
	if err := blobs.Check(checkCtx); err != nil {
		return nil, fmt.Errorf("storage: %w", err)
	}
	return blobs, nil
}

// ingestGRPCURL is where setup guides send OTLP/gRPC exports, or nil when it is turned off.
func ingestGRPCURL(cfg *config.Config) *url.URL {
	if !cfg.OTLP.GRPCEnabled {
		return nil
	}
	return cfg.IngestGRPCURL
}

func rateLimit(r *config.RateLimit) *store.RateLimit {
	if r == nil {
		return nil
	}
	return &store.RateLimit{Count: r.Count, Window: r.Window}
}
