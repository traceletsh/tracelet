// Command gosdk sends a typical mix of Sentry payloads from the Go SDK to SENTRY_DSN. Local
// paths are replaced before sending, so fixtures carry no machine details.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
)

func scrub(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	b, err := json.Marshal(event)
	if err != nil {
		return event
	}
	text := string(b)
	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	for _, r := range [][2]string{{wd, "/app"}, {home, "/home/user"}} {
		if r[0] != "" {
			text = strings.ReplaceAll(text, r[0], r[1])
		}
	}
	var out sentry.Event
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return event
	}
	return &out
}

func checkout(items []int) (int, error) {
	if len(items) == 0 {
		return 0, errors.New("cart is empty")
	}
	return items[0], nil
}

func loadOrder(tx *sentry.Span) {
	hub := sentry.CurrentHub().Clone()
	hub.Scope().SetSpan(tx)
	hub.CaptureException(errors.New("order not found"))
}

func main() {
	err := sentry.Init(sentry.ClientOptions{
		Dsn:                   os.Getenv("SENTRY_DSN"),
		ServerName:            "app-server-1",
		Release:               "shop@1.4.2",
		Environment:           "production",
		EnableTracing:         true,
		TracesSampleRate:      1.0,
		BeforeSend:            scrub,
		BeforeSendTransaction: scrub,
	})
	if err != nil {
		panic(err)
	}
	defer sentry.Flush(5 * time.Second)

	sentry.ConfigureScope(func(scope *sentry.Scope) {
		scope.SetUser(sentry.User{ID: "42", Email: "jane@example.com"})
		scope.SetTag("customer.plan", "pro")
	})
	sentry.AddBreadcrumb(&sentry.Breadcrumb{Category: "cart", Message: "Loaded cart", Level: sentry.LevelInfo})

	if _, err := checkout(nil); err != nil {
		sentry.CaptureException(err)
	}
	sentry.CaptureMessage("Payment provider responded slowly")

	tx := sentry.StartTransaction(context.Background(), "POST /orders",
		sentry.WithOpName("http.server"), sentry.WithTransactionSource(sentry.SourceRoute))
	query := tx.StartChild("db.query", sentry.WithDescription("SELECT * FROM orders WHERE id = $1"))
	query.SetData("db.system", "postgresql")
	query.Finish()
	loadOrder(tx)
	tx.Status = sentry.SpanStatusNotFound
	tx.Finish()

	func() {
		defer func() {
			if r := recover(); r != nil {
				sentry.CurrentHub().Recover(r)
			}
		}()
		var orders map[string]int
		orders["1001"]++
	}()
}
