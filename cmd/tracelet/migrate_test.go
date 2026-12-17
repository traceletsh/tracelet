package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
)

func TestMigrateCommand(t *testing.T) {
	url := "sqlite://" + filepath.Join(t.TempDir(), "m.db")
	env := func(k string) string {
		if k == "TRACELET_DATABASE_URL" {
			return url
		}
		return ""
	}

	var out bytes.Buffer
	if err := run(context.Background(), []string{"migrate"}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "applied migrations") {
		t.Fatalf("first run output = %q", out.String())
	}

	out.Reset()
	if err := run(context.Background(), []string{"migrate"}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "up to date") {
		t.Fatalf("second run output = %q", out.String())
	}
}

func TestPrepareSchemaRefusesPendingWithoutAutoMigrate(t *testing.T) {
	d, err := db.Open(t.Context(), dbtest.Config("sqlite://"+filepath.Join(t.TempDir(), "p.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	logger := slog.New(slog.DiscardHandler)
	if err := prepareSchema(t.Context(), d, false, logger); !errors.Is(err, errPendingMigrations) {
		t.Fatalf("err = %v, want errPendingMigrations", err)
	}
	if err := prepareSchema(t.Context(), d, true, logger); err != nil {
		t.Fatalf("auto-migrate: %v", err)
	}
	if err := prepareSchema(t.Context(), d, false, logger); err != nil {
		t.Fatalf("after migrating: %v", err)
	}
}
