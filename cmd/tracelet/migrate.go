package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/db"
)

var errPendingMigrations = errors.New("database has pending migrations; run `tracelet migrate` or set TRACELET_DATABASE_AUTO_MIGRATE=true")

func migrate(ctx context.Context, stdout io.Writer, getenv func(string) string) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	database, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()

	applied, err := database.Migrate(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if len(applied) == 0 {
		_, err = fmt.Fprintln(stdout, "database is up to date")
		return err
	}
	_, err = fmt.Fprintf(stdout, "applied migrations: %v\n", applied)
	return err
}

func prepareSchema(ctx context.Context, database *db.DB, autoMigrate bool, logger *slog.Logger) error {
	if !autoMigrate {
		pending, err := database.HasPendingMigrations(ctx)
		if err != nil {
			return err
		}
		if pending {
			return errPendingMigrations
		}
		return nil
	}

	applied, err := database.Migrate(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	logger.Info("database ready", "dialect", database.Dialect, "migrations_applied", applied)
	return nil
}
