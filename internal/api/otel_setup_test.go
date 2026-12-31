package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestOtelSetup(t *testing.T) {
	c := newCLI(t)
	var setup otelSetupJSON
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/web/otel/setup", nil).decode(t, &setup)
	if len(setup.Transports) != 2 || setup.Transports[0].ID != "http" || setup.Transports[1].ID != "grpc" {
		t.Fatalf("transports = %+v", setup.Transports)
	}
	for i, want := range []string{
		"OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf\nOTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.tracelet.test\nOTEL_EXPORTER_OTLP_HEADERS=x-tracelet-key=",
		"OTEL_EXPORTER_OTLP_PROTOCOL=grpc\nOTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.tracelet.test:4317\nOTEL_EXPORTER_OTLP_HEADERS=x-tracelet-key=",
	} {
		if code := setup.Transports[i].Code; !strings.HasPrefix(code, want) || len(code) != len(want)+32 {
			t.Errorf("%s settings:\n%s", setup.Transports[i].ID, code)
		}
	}
	env := setup.Guides[0].Steps[1].Code
	for _, want := range []string{"OTEL_SERVICE_NAME=web\n", "OTEL_EXPORTER_OTLP_ENDPOINT=https://ingest.tracelet.test\n", "OTEL_EXPORTER_OTLP_HEADERS=x-tracelet-key="} {
		if !strings.Contains(env, want) {
			t.Errorf("environment lacks %q:\n%s", want, env)
		}
	}

	for _, g := range setup.Guides {
		if !slices.ContainsFunc(g.Steps, func(s setupStepJSON) bool {
			return strings.Contains(s.Title+s.Description, "logs") || strings.Contains(s.Description, "logging")
		}) {
			t.Errorf("the %s guide does not say how logs are sent", g.ID)
		}
	}

	c.owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": "API", "platform": "go"})
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api/otel/setup", nil).decode(t, &setup)
	if setup.Guides[0].ID != "go" {
		t.Fatalf("a Go project starts with %s", setup.Guides[0].ID)
	}
}
