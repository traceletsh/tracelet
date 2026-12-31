package api

import (
	"net/http"
	"slices"

	"github.com/traceletsh/tracelet/internal/dsn"
	"github.com/traceletsh/tracelet/internal/store"
)

type logSetupJSON struct {
	Sentry []setupGuideJSON `json:"sentry"`
	OTel   []setupGuideJSON `json:"otel"`
}

// logSetup returns how to send logs with a Sentry SDK or with OpenTelemetry, with a client key
// of the chosen project, or else the first, filled in, the guide for its platform first.
func (a *API) logSetup(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	projects, err := a.store.Projects(r.Context(), m.ID)
	if err != nil {
		return err
	}
	if len(projects) == 0 {
		return errNotFound
	}
	p := projects[0]
	if slug := r.URL.Query().Get("project"); slug != "" {
		i := slices.IndexFunc(projects, func(p store.Project) bool { return p.Slug == slug })
		if i < 0 {
			return errNotFound
		}
		p = projects[i]
	}
	keys, err := a.store.ProjectKeys(r.Context(), p.ID)
	if err != nil {
		return err
	}
	dsnValue := "<your DSN>"
	for _, k := range keys {
		if k.Active {
			dsnValue = dsn.Build(a.ingestURL, k.PublicKey, k.ProjectID)
			break
		}
	}
	first := map[string]string{"python": "python", "node": "node", "javascript": "browser", "go": "go"}[p.Platform]
	writeJSON(w, http.StatusOK, logSetupJSON{
		Sentry: firstGuide(logGuides(dsnValue), first),
		OTel:   firstGuide(otelGuides(a.otlpEndpoint(), clientKey(keys), p.Slug), otelGuideFor(p)),
	})
	return nil
}

func logGuides(dsnValue string) []setupGuideJSON {
	return []setupGuideJSON{
		{
			ID:    "python",
			Label: "Python",
			Steps: []setupStepJSON{
				{Title: "Install the Sentry SDK", Language: "shell", Code: "pip install sentry-sdk"},
				{
					Title:       "Turn logs on",
					Description: "Records from the logging module are sent too, from INFO up.",
					Language:    "python",
					Code: `import logging
import sentry_sdk

sentry_sdk.init(dsn="` + dsnValue + `", enable_logs=True)

sentry_sdk.logger.info("Order {order_id} placed", order_id=42)
logging.getLogger(__name__).warning("Stock low")
`,
				},
			},
		},
		{
			ID:    "node",
			Label: "Node.js",
			Steps: []setupStepJSON{
				{Title: "Install the Sentry SDK", Language: "shell", Code: "npm install @sentry/node"},
				{
					Title:       "Turn logs on",
					Description: "The console integration sends console.log, warn and error calls too.",
					Language:    "javascript",
					Code: `import * as Sentry from "@sentry/node";

Sentry.init({
  dsn: "` + dsnValue + `",
  enableLogs: true,
  integrations: [Sentry.consoleLoggingIntegration({ levels: ["log", "warn", "error"] })],
});

Sentry.logger.info(Sentry.logger.fmt` + "`Order ${orderId} placed`" + `, { plan: "pro" });
`,
				},
			},
		},
		{
			ID:    "browser",
			Label: "Browser",
			Steps: []setupStepJSON{
				{Title: "Install the Sentry SDK", Language: "shell", Code: "npm install @sentry/browser"},
				{
					Title:    "Turn logs on",
					Language: "javascript",
					Code: `import * as Sentry from "@sentry/browser";

Sentry.init({ dsn: "` + dsnValue + `", enableLogs: true });

Sentry.logger.warn("Checkout took too long", { step: "payment" });
`,
				},
			},
		},
		{
			ID:    "go",
			Label: "Go",
			Steps: []setupStepJSON{
				{Title: "Install the Sentry SDK", Language: "shell", Code: "go get github.com/getsentry/sentry-go"},
				{
					Title:       "Send logs",
					Description: "Pass the request's context, so each record links to its trace.",
					Language:    "go",
					Code: `sentry.Init(sentry.ClientOptions{Dsn: "` + dsnValue + `"})
defer sentry.Flush(2 * time.Second)

logger := sentry.NewLogger(ctx)
logger.Info().String("queue", "emails").Emitf("processed %d jobs", n)
`,
				},
			},
		},
	}
}
