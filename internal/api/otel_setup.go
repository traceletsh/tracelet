package api

import (
	"net/http"
	"slices"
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
	key := "<your client key>"
	for _, k := range keys {
		if k.Active {
			key = k.PublicKey
			break
		}
	}
	// Exporters add /v1/traces to the HTTP endpoint themselves.
	endpoint := strings.TrimRight(a.ingestURL.Scheme+"://"+a.ingestURL.Host+a.ingestURL.Path, "/")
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
	guides := otelGuides(endpoint, key, p.Slug)
	first := map[string]string{"python": "python", "node": "node", "javascript": "node", "go": "go"}[p.Platform]
	slices.SortStableFunc(guides, func(x, y setupGuideJSON) int {
		switch {
		case x.ID == first && y.ID != first:
			return -1
		case y.ID == first && x.ID != first:
			return 1
		}
		return 0
	})
	writeJSON(w, http.StatusOK, otelSetupJSON{Transports: transports, Guides: guides})
	return nil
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
				{Title: "Run the app with the agent", Language: "shell", Code: "java -javaagent:opentelemetry-javaagent.jar -jar app.jar"},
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
			},
		},
	}
}
