package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func codeOf(steps []setupStepJSON) string {
	var b strings.Builder
	for _, s := range steps {
		b.WriteString(s.Code + "\n")
	}
	return b.String()
}

func TestOtelSetup(t *testing.T) {
	c := newCLI(t)
	var setup otelSetupJSON
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/web/otel/setup", nil).decode(t, &setup)
	if len(setup.Transports) != 2 || setup.Transports[0].ID != "http" || setup.Transports[1].ID != "grpc" {
		t.Fatalf("transports = %+v", setup.Transports)
	}
	for _, c := range []struct {
		transport int
		want      []string
		not       string
	}{
		{0, []string{
			"OTEL_SERVICE_NAME=web\n", "OTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.tracelet.test\n",
			"OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf\n", "OTEL_EXPORTER_OTLP_HEADERS=x-tracelet-key=",
		}, "grpc"},
		{1, []string{
			"OTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.tracelet.test:4317\n", "OTEL_EXPORTER_OTLP_PROTOCOL=grpc\n",
		}, "http/protobuf"},
	} {
		tr := setup.Transports[c.transport]
		env := tr.Guides[0].Steps[1].Code
		for _, want := range c.want {
			if !strings.Contains(env, want) {
				t.Errorf("%s environment lacks %q:\n%s", tr.ID, want, env)
			}
		}
		if strings.Contains(env, c.not) {
			t.Errorf("%s environment names %s:\n%s", tr.ID, c.not, env)
		}
		for _, g := range tr.Guides {
			if !slices.ContainsFunc(g.Steps, func(s setupStepJSON) bool {
				return strings.Contains(s.Title+s.Description, "logs") || strings.Contains(s.Description, "logging")
			}) {
				t.Errorf("the %s guide does not say how logs are sent", g.ID)
			}
			if !slices.ContainsFunc(g.Steps, func(s setupStepJSON) bool {
				return strings.Contains(s.Title+s.Description, "trac")
			}) {
				t.Errorf("the %s guide does not say what is traced", g.ID)
			}
		}
	}

	// Python and Go install, and Go builds, the exporter of the transport.
	guide := func(transport int, id string) string {
		i := slices.IndexFunc(setup.Transports[transport].Guides, func(g setupGuideJSON) bool { return g.ID == id })
		return codeOf(setup.Transports[transport].Guides[i].Steps)
	}
	for _, c := range []struct {
		transport int
		id        string
		want, not []string
	}{
		{0, "python", []string{"opentelemetry-exporter-otlp-proto-http"}, []string{"proto-grpc"}},
		{1, "python", []string{"opentelemetry-exporter-otlp-proto-grpc"}, []string{"proto-http"}},
		{0, "go", []string{"otlptracehttp.New", "otlploghttp.New", "otlptrace/otlptracehttp", "otlplog/otlploghttp"}, []string{"grpc"}},
		{1, "go", []string{"otlptracegrpc.New", "otlploggrpc.New", "otlptrace/otlptracegrpc", "otlplog/otlploggrpc"}, []string{"otlptracehttp", "otlploghttp"}},
	} {
		code := guide(c.transport, c.id)
		for _, want := range c.want {
			if !strings.Contains(code, want) {
				t.Errorf("%s over %s lacks %q", c.id, setup.Transports[c.transport].ID, want)
			}
		}
		for _, not := range c.not {
			if strings.Contains(code, not) {
				t.Errorf("%s over %s names %q", c.id, setup.Transports[c.transport].ID, not)
			}
		}
	}

	c.owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": "API", "platform": "go"})
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api/otel/setup", nil).decode(t, &setup)
	for _, tr := range setup.Transports {
		if len(tr.Guides) != 1 || tr.Guides[0].ID != "go" {
			t.Errorf("a Go project's %s guides = %+v", tr.ID, tr.Guides)
		}
	}
}
