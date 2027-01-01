package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

func TestRunVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"version"}, nil, &out, &bytes.Buffer{}, noEnv); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "tracelet dev") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stderr bytes.Buffer
	err := run(context.Background(), []string{"nope"}, nil, &bytes.Buffer{}, &stderr, noEnv)
	if !errors.Is(err, errUsage) {
		t.Fatalf("err = %v, want errUsage", err)
	}
	if !strings.Contains(stderr.String(), "Usage:") {
		t.Fatalf("usage not printed: %q", stderr.String())
	}
}

func TestServeInvalidConfig(t *testing.T) {
	env := func(k string) string {
		if k == "TRACELET_SERVER_LOG_FORMAT" {
			return "xml"
		}
		return ""
	}
	err := run(context.Background(), []string{"serve"}, nil, &bytes.Buffer{}, &bytes.Buffer{}, env)
	if err == nil || !strings.Contains(err.Error(), "TRACELET_SERVER_LOG_FORMAT") {
		t.Fatalf("err = %v", err)
	}
}
