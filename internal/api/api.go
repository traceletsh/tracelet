// Package api serves the JSON API under /api/v1 that the web UI uses.
package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
)

type Options struct {
	Store *store.Store
	// Traces and Logs keep spans and log records; Store keeps them when nil.
	Traces    store.TraceStore
	Logs      store.LogStore
	Auth      config.Auth
	PublicURL *url.URL
	IngestURL *url.URL
	// IngestGRPCURL is where OTLP/gRPC exports go, nil when the server does not take them.
	IngestGRPCURL *url.URL
	Logger        *slog.Logger
	Passwords     auth.PasswordParams
	// KeysChanged is called after a client key or project changes, so that ingestion stops
	// trusting what it cached about them.
	KeysChanged func()
	// Alerts sends test alerts from the channel settings.
	Alerts AlertTester
	// Email is whether this server can send email, which email alert channels need.
	Email bool
	// Summaries sends weekly summary previews; WeeklySummary says whether and when summaries go out.
	Summaries     SummaryPreviewer
	WeeklySummary WeeklySummary
	// SourceMapRetention is how long bundles are kept after they were last used.
	SourceMapRetention time.Duration
	Uptime             config.Uptime
	// UptimeChecker tries uptime settings before they are saved; one following Uptime's
	// settings is used when nil.
	UptimeChecker UptimeChecker
}

type API struct {
	store              *store.Store
	traces             store.TraceStore
	logs               store.LogStore
	cfg                config.Auth
	publicURL          *url.URL
	ingestURL          *url.URL
	ingestGRPCURL      *url.URL
	secureCookie       bool
	logger             *slog.Logger
	passwords          *auth.PasswordVerifier
	limiter            *auth.Limiter
	keysChanged        func()
	alerts             AlertTester
	email              bool
	summaries          SummaryPreviewer
	weeklySummary      WeeklySummary
	sourceMapRetention time.Duration
	uptime             config.Uptime
	uptimeChecker      UptimeChecker
	now                func() time.Time
	handler            http.Handler
}

func New(o Options) (*API, error) {
	if o.KeysChanged == nil {
		o.KeysChanged = func() {}
	}
	if o.Traces == nil {
		o.Traces = o.Store
	}
	if o.Logs == nil {
		o.Logs = o.Store
	}
	if o.UptimeChecker == nil {
		o.UptimeChecker = uptime.NewChecker(o.Uptime.AllowPrivateNetworks)
	}
	a := &API{
		store:              o.Store,
		traces:             o.Traces,
		logs:               o.Logs,
		cfg:                o.Auth,
		publicURL:          o.PublicURL,
		ingestURL:          o.IngestURL,
		ingestGRPCURL:      o.IngestGRPCURL,
		secureCookie:       o.PublicURL.Scheme == "https",
		logger:             o.Logger,
		passwords:          &auth.PasswordVerifier{Params: o.Passwords, MaxConcurrent: o.Auth.LoginMaxConcurrentHashes},
		limiter:            auth.NewLimiter(o.Auth.LoginMaxAttempts, o.Auth.LoginWindow),
		keysChanged:        o.KeysChanged,
		alerts:             o.Alerts,
		email:              o.Email,
		summaries:          o.Summaries,
		weeklySummary:      o.WeeklySummary,
		sourceMapRetention: o.SourceMapRetention,
		uptime:             o.Uptime,
		uptimeChecker:      o.UptimeChecker,
		now:                time.Now,
	}

	mux := http.NewServeMux()
	a.routes(mux)

	// Browsers send Sec-Fetch-Site or Origin on every cross-site request; rejecting those for
	// state-changing methods stops CSRF without tokens. The session cookie is SameSite=Lax too.
	csrf := http.NewCrossOriginProtection()
	if err := csrf.AddTrustedOrigin(o.PublicURL.Scheme + "://" + o.PublicURL.Host); err != nil {
		return nil, err
	}
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, &Error{Status: http.StatusForbidden, Code: "cross_origin", Message: "Cross-origin request rejected."})
	}))

	a.handler = csrf.Handler(a.withSession(mux))
	return a, nil
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a.handler.ServeHTTP(w, r)
}

type router interface {
	Handle(pattern string, handler http.Handler)
}

func (a *API) routes(mux router) {
	mux.Handle("GET /api/v1/instance", a.handle(a.instance))
	mux.Handle("POST /api/v1/setup", a.handle(a.setup))

	mux.Handle("POST /api/v1/auth/login", a.handle(a.login))
	mux.Handle("POST /api/v1/auth/logout", a.handle(a.logout))
	mux.Handle("POST /api/v1/auth/signup", a.handle(a.signup))
	mux.Handle("GET /api/v1/me", a.handle(a.requireUser(a.me)))

	mux.Handle("POST /api/v1/organizations", a.handle(a.requireUser(a.createOrganization)))
	mux.Handle("PATCH /api/v1/organizations/{org}", a.handle(a.requireMember(a.updateOrganization)))
	mux.Handle("POST /api/v1/organizations/{org}/onboarding/complete", a.handle(a.requireMember(a.completeOnboarding)))
	mux.Handle("GET /api/v1/organizations/{org}/members", a.handle(a.requireMember(a.listMembers)))
	mux.Handle("PATCH /api/v1/organizations/{org}/members/{user}", a.handle(a.requireMember(a.updateMember)))
	mux.Handle("DELETE /api/v1/organizations/{org}/members/{user}", a.handle(a.requireMember(a.removeMember)))
	mux.Handle("GET /api/v1/organizations/{org}/invites", a.handle(a.requireMember(a.listInvites)))
	mux.Handle("POST /api/v1/organizations/{org}/invites", a.handle(a.requireMember(a.createInvite)))
	mux.Handle("DELETE /api/v1/organizations/{org}/invites/{invite}", a.handle(a.requireMember(a.revokeInvite)))

	mux.Handle("GET /api/v1/organizations/{org}/projects", a.handle(a.requireMember(a.listProjects)))
	mux.Handle("POST /api/v1/organizations/{org}/projects", a.handle(a.requireMember(a.createProject)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}", a.handle(a.requireProject(a.getProject)))
	mux.Handle("PATCH /api/v1/organizations/{org}/projects/{project}", a.handle(a.requireProject(a.updateProject)))
	mux.Handle("DELETE /api/v1/organizations/{org}/projects/{project}", a.handle(a.requireProject(a.deleteProject)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/keys", a.handle(a.requireProject(a.listProjectKeys)))
	mux.Handle("POST /api/v1/organizations/{org}/projects/{project}/keys", a.handle(a.requireProject(a.createProjectKey)))
	mux.Handle("PATCH /api/v1/organizations/{org}/projects/{project}/keys/{key}", a.handle(a.requireProject(a.updateProjectKey)))
	mux.Handle("DELETE /api/v1/organizations/{org}/projects/{project}/keys/{key}", a.handle(a.requireProject(a.deleteProjectKey)))

	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/overview", a.handle(a.requireProject(a.projectOverview)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/releases", a.handle(a.requireProject(a.listReleases)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/releases/{version}", a.handle(a.requireProject(a.getReleaseHealth)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/sourcemaps", a.handle(a.requireProject(a.listBundles)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/sourcemaps/setup", a.handle(a.requireProject(a.sourceMapSetup)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/otel/setup", a.handle(a.requireProject(a.otelSetup)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/sdk/setup", a.handle(a.requireProject(a.sdkSetup)))
	mux.Handle("GET /api/v1/organizations/{org}/projects/{project}/sourcemaps/{bundle}/files", a.handle(a.requireProject(a.listBundleFiles)))
	mux.Handle("DELETE /api/v1/organizations/{org}/projects/{project}/sourcemaps/{bundle}", a.handle(a.requireProject(a.deleteBundle)))

	mux.Handle("GET /api/v1/organizations/{org}/environments", a.handle(a.requireMember(a.listEnvironments)))
	mux.Handle("GET /api/v1/organizations/{org}/releases", a.handle(a.requireMember(a.listOrganizationReleases)))
	mux.Handle("GET /api/v1/organizations/{org}/releases/health", a.handle(a.requireMember(a.listReleaseHealth)))
	mux.Handle("GET /api/v1/organizations/{org}/issues", a.handle(a.requireMember(a.listIssues)))
	mux.Handle("GET /api/v1/organizations/{org}/traces", a.handle(a.requireMember(a.listTraces)))
	mux.Handle("GET /api/v1/organizations/{org}/traces/{trace}", a.handle(a.requireMember(a.getTrace)))
	mux.Handle("GET /api/v1/organizations/{org}/logs", a.handle(a.requireMember(a.listLogs)))
	mux.Handle("GET /api/v1/organizations/{org}/logs/volume", a.handle(a.requireMember(a.logVolume)))
	mux.Handle("GET /api/v1/organizations/{org}/logs/patterns", a.handle(a.requireMember(a.logPatterns)))
	mux.Handle("GET /api/v1/organizations/{org}/logs/setup", a.handle(a.requireMember(a.logSetup)))
	mux.Handle("GET /api/v1/organizations/{org}/crons", a.handle(a.requireMember(a.listMonitors)))
	mux.Handle("POST /api/v1/organizations/{org}/crons", a.handle(a.requireManager(a.createMonitor)))
	mux.Handle("GET /api/v1/organizations/{org}/crons/{monitor}", a.handle(a.requireMember(a.getMonitor)))
	mux.Handle("PATCH /api/v1/organizations/{org}/crons/{monitor}", a.handle(a.requireMember(a.updateMonitor)))
	mux.Handle("DELETE /api/v1/organizations/{org}/crons/{monitor}", a.handle(a.requireManager(a.deleteMonitor)))
	mux.Handle("GET /api/v1/organizations/{org}/crons/{monitor}/runs", a.handle(a.requireMember(a.listMonitorRuns)))
	mux.Handle("GET /api/v1/organizations/{org}/crons/{monitor}/setup", a.handle(a.requireMember(a.monitorSetup)))
	mux.Handle("GET /api/v1/organizations/{org}/uptime", a.handle(a.requireMember(a.listUptimeChecks)))
	mux.Handle("POST /api/v1/organizations/{org}/uptime", a.handle(a.requireManager(a.createUptimeCheck)))
	mux.Handle("POST /api/v1/organizations/{org}/uptime/test", a.handle(a.requireManager(a.testUptimeCheck)))
	mux.Handle("GET /api/v1/organizations/{org}/uptime/{check}", a.handle(a.requireMember(a.getUptimeCheck)))
	mux.Handle("PATCH /api/v1/organizations/{org}/uptime/{check}", a.handle(a.requireMember(a.updateUptimeCheck)))
	mux.Handle("DELETE /api/v1/organizations/{org}/uptime/{check}", a.handle(a.requireManager(a.deleteUptimeCheck)))
	mux.Handle("GET /api/v1/organizations/{org}/uptime/{check}/stats", a.handle(a.requireMember(a.getUptimeStats)))
	mux.Handle("GET /api/v1/organizations/{org}/uptime/{check}/results", a.handle(a.requireMember(a.listUptimeResults)))
	mux.Handle("PATCH /api/v1/organizations/{org}/issues", a.handle(a.requireMember(a.updateIssues)))
	mux.Handle("GET /api/v1/organizations/{org}/issues/{issue}", a.handle(a.requireIssue(a.getIssue)))
	mux.Handle("PATCH /api/v1/organizations/{org}/issues/{issue}", a.handle(a.requireIssue(a.updateIssue)))
	mux.Handle("GET /api/v1/organizations/{org}/issues/{issue}/events", a.handle(a.requireIssue(a.listIssueEvents)))
	mux.Handle("GET /api/v1/organizations/{org}/issues/{issue}/tags", a.handle(a.requireIssue(a.listIssueTags)))
	mux.Handle("GET /api/v1/organizations/{org}/issues/{issue}/tags/{key}", a.handle(a.requireIssue(a.getIssueTag)))
	mux.Handle("GET /api/v1/organizations/{org}/issues/{issue}/events/{event}", a.handle(a.requireIssue(a.getIssueEvent)))

	mux.Handle("GET /api/v1/organizations/{org}/notifications", a.handle(a.requireMember(a.getNotifications)))
	mux.Handle("PATCH /api/v1/organizations/{org}/notifications", a.handle(a.requireMember(a.updateNotifications)))
	mux.Handle("POST /api/v1/organizations/{org}/notifications/weekly-summary/preview", a.handle(a.requireMember(a.previewSummary)))

	mux.Handle("GET /api/v1/organizations/{org}/tokens", a.handle(a.requireManager(a.listTokens)))
	mux.Handle("POST /api/v1/organizations/{org}/tokens", a.handle(a.requireManager(a.createToken)))
	mux.Handle("DELETE /api/v1/organizations/{org}/tokens/{token}", a.handle(a.requireManager(a.deleteToken)))

	mux.Handle("GET /api/v1/alerts/webhook-verification", a.handle(a.requireUser(a.webhookVerification)))
	mux.Handle("GET /api/v1/organizations/{org}/alerts/channels", a.handle(a.requireAlerts(a.listChannels)))
	mux.Handle("POST /api/v1/organizations/{org}/alerts/channels", a.handle(a.requireAlerts(a.createChannel)))
	mux.Handle("PATCH /api/v1/organizations/{org}/alerts/channels/{channel}", a.handle(a.requireAlerts(a.updateChannel)))
	mux.Handle("DELETE /api/v1/organizations/{org}/alerts/channels/{channel}", a.handle(a.requireAlerts(a.deleteChannel)))
	mux.Handle("POST /api/v1/organizations/{org}/alerts/channels/{channel}/test", a.handle(a.requireAlerts(a.testChannel)))
	mux.Handle("GET /api/v1/organizations/{org}/alerts/rules", a.handle(a.requireAlerts(a.listRules)))
	mux.Handle("POST /api/v1/organizations/{org}/alerts/rules", a.handle(a.requireAlerts(a.createRule)))
	mux.Handle("PATCH /api/v1/organizations/{org}/alerts/rules/{rule}", a.handle(a.requireAlerts(a.updateRule)))
	mux.Handle("DELETE /api/v1/organizations/{org}/alerts/rules/{rule}", a.handle(a.requireAlerts(a.deleteRule)))

	mux.Handle("GET /api/v1/invites/{token}", a.handle(a.getInvite))
	mux.Handle("POST /api/v1/invites/{token}/accept", a.handle(a.acceptInvite))

	mux.Handle("/api/", a.handle(func(http.ResponseWriter, *http.Request) error { return errNotFound }))
}
