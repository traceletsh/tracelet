package api

import (
	"net/http"
	"strings"

	"github.com/traceletsh/tracelet/internal/store"
)

type otelSetupJSON struct {
	Transports []otelTransportJSON `json:"transports"`
}

// otelTransportJSON is how to send over one OTLP transport: the guides for each language set it
// up, as exporters need different settings, and in Python and Go different packages, for each.
type otelTransportJSON struct {
	ID     string           `json:"id"`
	Label  string           `json:"label"`
	Guides []setupGuideJSON `json:"guides"`
}

// otlpTransport is where exporters send over one transport.
type otlpTransport struct {
	grpc     bool
	endpoint string
}

func (t otlpTransport) protocol() string {
	if t.grpc {
		return "grpc"
	}
	return "http/protobuf"
}

// otelSetup returns how to send a project's traces and logs with OpenTelemetry, with this
// server's address and the project's client key filled in.
func (a *API) otelSetup(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	keys, err := a.store.ProjectKeys(r.Context(), p.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, otelSetupJSON{Transports: a.otelTransports(clientKey(keys), p)})
	return nil
}

// otelTransports are the guides for each transport the server takes, HTTP first: it passes any
// proxy, and browsers can use it.
func (a *API) otelTransports(key string, p store.Project) []otelTransportJSON {
	// Exporters add /v1/traces and /v1/logs to the HTTP endpoint themselves.
	httpEndpoint := strings.TrimRight(a.ingestURL.Scheme+"://"+a.ingestURL.Host+a.ingestURL.Path, "/")
	pick := func(guides []setupGuideJSON) []setupGuideJSON { return guidesFor(guides, p.Platform) }
	out := []otelTransportJSON{{
		ID: "http", Label: "HTTP",
		Guides: pick(otelGuides(otlpTransport{endpoint: httpEndpoint}, key, p.Slug)),
	}}
	if a.ingestGRPCURL != nil {
		out = append(out, otelTransportJSON{
			ID: "grpc", Label: "gRPC",
			Guides: pick(otelGuides(otlpTransport{grpc: true, endpoint: a.ingestGRPCURL.String()}, key, p.Slug)),
		})
	}
	return out
}

// clientKey is the first active key, which setup guides fill in.
func clientKey(keys []store.ProjectKey) string {
	for _, k := range keys {
		if k.Active {
			return k.PublicKey
		}
	}
	return "<your client key>"
}

func otelGuides(t otlpTransport, key, service string) []setupGuideJSON {
	configure := setupStepJSON{
		Title:       "Point the exporter at Tracelet",
		Description: "Release and environment come from service.version and deployment.environment.name.",
		Language:    "shell",
		Code: "export OTEL_SERVICE_NAME=" + service + "\n" +
			"export OTEL_EXPORTER_OTLP_ENDPOINT=" + t.endpoint + "\n" +
			"export OTEL_EXPORTER_OTLP_PROTOCOL=" + t.protocol() + "\n" +
			"export OTEL_EXPORTER_OTLP_HEADERS=x-tracelet-key=" + key + "\n" +
			"export OTEL_RESOURCE_ATTRIBUTES=service.version=1.0.0,deployment.environment.name=production",
	}
	customSpan := func(description, language, code string) setupStepJSON {
		if description == "" {
			description = "Wrap work that requests are not timed by, such as a slow function or a background job, in a span."
		}
		return setupStepJSON{Title: "Trace your own code", Description: description, Language: language, Code: code}
	}
	return []setupGuideJSON{
		{
			ID:    "python",
			Label: "Python",
			Steps: []setupStepJSON{
				{
					Title:       "Install the OpenTelemetry distro",
					Description: "The bootstrap step adds instrumentation for the libraries the app uses, such as Flask, Django or requests.",
					Language:    "shell",
					Code:        "pip install opentelemetry-distro opentelemetry-exporter-otlp\nopentelemetry-bootstrap -a install",
				},
				configure,
				{
					Title:       "Run the app instrumented",
					Description: "Requests, database queries and outgoing HTTP calls are traced; an exception raised in a request becomes an issue.",
					Language:    "shell",
					Code:        "opentelemetry-instrument python app.py",
				},
				customSpan("", "python", `from opentelemetry import trace

tracer = trace.get_tracer(__name__)

with tracer.start_as_current_span("send invoices"):
    send_invoices()
`),
				{
					Title: "Send logs",
					Description: "Records from the logging module are sent with no other change; log.exception and error records with exc_info become issues. " +
						"Python only logs WARNING and up unless the app sets a level.",
					Language: "python",
					Code:     "logging.basicConfig(level=logging.INFO)",
				},
			},
		},
		{
			ID:    "node",
			Label: "Node.js",
			Steps: []setupStepJSON{
				{
					Title:    "Install the OpenTelemetry SDK",
					Language: "shell",
					Code:     "npm install @opentelemetry/api @opentelemetry/sdk-node @opentelemetry/auto-instrumentations-node",
				},
				configure,
				{
					Title:       "Run the app instrumented",
					Description: "The register module starts the SDK before the app loads, so HTTP servers, clients and databases are traced; an error thrown in a request becomes an issue.",
					Language:    "shell",
					Code:        "node --require @opentelemetry/auto-instrumentations-node/register app.js",
				},
				customSpan("", "javascript", `const { trace } = require("@opentelemetry/api");

const tracer = trace.getTracer("app");

await tracer.startActiveSpan("send invoices", async (span) => {
  try {
    await sendInvoices();
  } finally {
    span.end();
  }
});
`),
				{
					Title: "Send logs",
					Description: "Records from pino are sent, linked to the request's trace; an error logged as err becomes an issue. " +
						"Winston needs @opentelemetry/winston-transport installed; console output is not sent.",
					Language: "javascript",
					Code: `const logger = require("pino")();

logger.info({ orderId: 1007 }, "order placed");
logger.error({ err }, "charge failed");
`,
				},
			},
		},
		{
			ID:    "java",
			Label: "Java",
			Steps: []setupStepJSON{
				{
					Title:    "Download the OpenTelemetry Java agent",
					Language: "shell",
					Code:     "curl -LO https://github.com/open-telemetry/opentelemetry-java-instrumentation/releases/latest/download/opentelemetry-javaagent.jar",
				},
				configure,
				{
					Title:       "Run the app with the agent",
					Description: "Requests, database queries and outgoing HTTP calls are traced, and records from java.util.logging, Logback and Log4j are sent. An exception thrown in a request, or logged as an error, becomes an issue.",
					Language:    "shell",
					Code:        "java -javaagent:opentelemetry-javaagent.jar -jar app.jar",
				},
				customSpan(
					"Add io.opentelemetry.instrumentation:opentelemetry-instrumentation-annotations to the build, then annotate methods that requests are not timed by, such as a slow function or a background job.",
					"java", `import io.opentelemetry.instrumentation.annotations.WithSpan;

@WithSpan
void sendInvoices() {
    // ...
}
`),
			},
		},
		{
			ID:    "go",
			Label: "Go",
			Steps: []setupStepJSON{
				{
					Title:    "Add the OpenTelemetry SDK",
					Language: "shell",
					Code: "go get go.opentelemetry.io/otel go.opentelemetry.io/otel/sdk \\\n" +
						"  go.opentelemetry.io/contrib/exporters/autoexport \\\n" +
						"  go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp \\\n" +
						"  github.com/XSAM/otelsql",
				},
				configure,
				{
					Title:       "Set up tracing in main",
					Description: "The exporter reads the variables above.",
					Language:    "go",
					Code: `exporter, err := autoexport.NewSpanExporter(ctx)
if err != nil {
	log.Fatal(err)
}
tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter))
defer tp.Shutdown(ctx)
otel.SetTracerProvider(tp)
otel.SetTextMapPropagator(propagation.TraceContext{})

http.ListenAndServe(":8080", otelhttp.NewHandler(mux, "server"))
`,
				},
				{
					Title:       "Trace outgoing calls and database queries",
					Description: "Pass the request's context to each call, so it joins the request's trace.",
					Language:    "go",
					Code: `client := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}
req, err := http.NewRequestWithContext(ctx, "GET", "https://api.example.com/rates", nil)
resp, err := client.Do(req)

db, err := otelsql.Open("postgres", databaseURL)
rows, err := db.QueryContext(ctx, "SELECT id FROM orders")
`,
				},
				customSpan("", "go", `ctx, span := otel.Tracer("app").Start(ctx, "send invoices")
defer span.End()
sendInvoices(ctx)
`),
				{
					Title:       "Record errors with their stack",
					Description: "Go records no stack by default; with one, errors group by where they happened.",
					Language:    "go",
					Code: `span := trace.SpanFromContext(ctx)
span.RecordError(err, trace.WithStackTrace(true))
span.SetStatus(codes.Error, err.Error())
`,
				},
				{
					Title:    "Add the slog bridge",
					Language: "shell",
					Code: "go get go.opentelemetry.io/otel/sdk/log go.opentelemetry.io/otel/log/global \\\n" +
						"  go.opentelemetry.io/contrib/bridges/otelslog",
				},
				{
					Title:       "Send logs with slog",
					Description: "Pass the request's context, so each record links to its trace. An error-level record with an error under the error key becomes an issue.",
					Language:    "go",
					Code: `logExporter, err := autoexport.NewLogExporter(ctx)
if err != nil {
	log.Fatal(err)
}
lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)))
defer lp.Shutdown(ctx)
global.SetLoggerProvider(lp)
slog.SetDefault(otelslog.NewLogger("app"))

slog.InfoContext(ctx, "order placed", "order", 1007)
slog.ErrorContext(ctx, "charge failed", "error", err)
`,
				},
			},
		},
	}
}
