package api

import (
	"net/http"
	"strings"

	"github.com/traceletsh/tracelet/internal/store"
)

type otelSetupJSON struct {
	Transports []otelTransportJSON `json:"transports"`
	Guides     []setupGuideJSON    `json:"guides"`
}

// otelTransportJSON is how exporters reach the server over one OTLP transport.
type otelTransportJSON struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Code  string `json:"code"`
}

// otelSetup returns how to send a project's traces with OpenTelemetry, with this server's
// address and the project's client key filled in, its platform's guide first.
func (a *API) otelSetup(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	keys, err := a.store.ProjectKeys(r.Context(), p.ID)
	if err != nil {
		return err
	}
	key := clientKey(keys)
	endpoint := a.otlpEndpoint()
	transports := []otelTransportJSON{{
		ID:    "http",
		Label: "HTTP",
		Code:  otelExporterEnv("http/protobuf", endpoint, key),
	}}
	if a.otlpGRPCURL != nil {
		transports = append(transports, otelTransportJSON{
			ID:    "grpc",
			Label: "gRPC",
			Code:  otelExporterEnv("grpc", a.otlpGRPCURL.String(), key),
		})
	}
	writeJSON(w, http.StatusOK, otelSetupJSON{Transports: transports, Guides: firstGuide(otelGuides(endpoint, key, p.Slug), otelGuideFor(p))})
	return nil
}

// otlpEndpoint is the OTLP/HTTP endpoint; exporters add /v1/traces and /v1/logs themselves.
func (a *API) otlpEndpoint() string {
	return strings.TrimRight(a.ingestURL.Scheme+"://"+a.ingestURL.Host+a.ingestURL.Path, "/")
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

func otelGuideFor(p store.Project) string {
	return map[string]string{"python": "python", "node": "node", "javascript": "node", "go": "go"}[p.Platform]
}

func otelExporterEnv(protocol, endpoint, key string) string {
	return "OTEL_EXPORTER_OTLP_PROTOCOL=" + protocol + "\n" +
		"OTEL_EXPORTER_OTLP_ENDPOINT=" + endpoint + "\n" +
		"OTEL_EXPORTER_OTLP_HEADERS=x-tracelet-key=" + key
}

func otelGuides(endpoint, key, service string) []setupGuideJSON {
	configure := setupStepJSON{
		Title:       "Point the exporter at Tracelet",
		Description: "Release and environment come from service.version and deployment.environment.name.",
		Language:    "shell",
		Code: "export OTEL_SERVICE_NAME=" + service + "\n" +
			"export OTEL_EXPORTER_OTLP_ENDPOINT=" + endpoint + "\n" +
			"export OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf\n" +
			"export OTEL_EXPORTER_OTLP_HEADERS=x-tracelet-key=" + key + "\n" +
			"export OTEL_RESOURCE_ATTRIBUTES=service.version=1.0.0,deployment.environment.name=production",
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
					Code:        "pip install opentelemetry-distro opentelemetry-exporter-otlp-proto-http\nopentelemetry-bootstrap -a install",
				},
				configure,
				{
					Title: "Send logs",
					Description: "Records from the logging module are sent with no other change; log.exception and error records with exc_info become issues. " +
						"Python only logs WARNING and up unless the app sets a level.",
					Language: "python",
					Code:     "logging.basicConfig(level=logging.INFO)",
				},
				{Title: "Run the app instrumented", Language: "shell", Code: "opentelemetry-instrument python app.py"},
			},
		},
		{
			ID:    "node",
			Label: "Node.js",
			Steps: []setupStepJSON{
				{
					Title:    "Install the OpenTelemetry SDK",
					Language: "shell",
					Code:     "npm install @opentelemetry/sdk-node @opentelemetry/auto-instrumentations-node",
				},
				configure,
				{
					Title:       "Run the app instrumented",
					Description: "The register module starts the SDK before the app loads, so HTTP servers, clients and databases are traced.",
					Language:    "shell",
					Code:        "node --require @opentelemetry/auto-instrumentations-node/register app.js",
				},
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
					Description: "Records from java.util.logging, Logback and Log4j are sent too; an error logged with an exception becomes an issue.",
					Language:    "shell",
					Code:        "java -javaagent:opentelemetry-javaagent.jar -jar app.jar",
				},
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
						"  go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp \\\n" +
						"  go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp",
				},
				configure,
				{
					Title:       "Set up tracing in main",
					Description: "The exporter reads the variables above.",
					Language:    "go",
					Code: `exporter, err := otlptracehttp.New(ctx)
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
						"  go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp \\\n" +
						"  go.opentelemetry.io/contrib/bridges/otelslog",
				},
				{
					Title:       "Send logs with slog",
					Description: "Pass the request's context, so each record links to its trace. An error-level record with an error under the error key becomes an issue.",
					Language:    "go",
					Code: `logExporter, err := otlploghttp.New(ctx)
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
