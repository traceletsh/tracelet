package sentry

import (
	"testing"

	"github.com/tracelet-sh/tracelet/internal/ingest/sentry/sentrytest"
)

type fixture = sentrytest.Fixture

const (
	fixtureKey     = sentrytest.Key
	fixtureProject = sentrytest.Project
)

func loadFixtures(t testing.TB) []fixture { return sentrytest.Load(t) }
