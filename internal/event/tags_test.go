package event_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/tracelet-sh/tracelet/internal/event"
)

func TestIndexedTags(t *testing.T) {
	handled := false
	e := &event.Event{
		Level: event.LevelError, ServerName: "web-1", Transaction: "/checkout", Environment: "production",
		Release: "1.2", Request: &event.Request{URL: "https://shop.example/" + strings.Repeat("a", 300)},
		User: &event.User{ID: "42", Email: "ada@example.com"},
		Contexts: map[string]any{
			"browser": map[string]any{"name": "Chrome", "version": "120.0"},
			"os":      map[string]any{"name": "macOS"},
			"device":  map[string]any{"family": "iPhone", "model": "iPhone15,2"},
			"runtime": "not an object",
		},
		Exceptions: []event.Exception{
			{Type: "KeyError"},
			{Type: "ValueError", Mechanism: &event.Mechanism{Type: "django", Handled: &handled}},
		},
		Tags: map[string]string{
			"customer": "acme", "level": "custom", "empty": "  ",
			"plan:tier-2.b_x": "pro", strings.Repeat("k", 32): "longest",
			strings.Repeat("k", 33): "too long", "with space": "x", "émoji": "x", "multi": "line\nbreak",
			"environment": "shadow", "release": "shadow",
		},
	}
	got := e.IndexedTags()
	if len([]rune(got["url"])) != event.MaxTagValueLength {
		t.Errorf("url not truncated: %d", len(got["url"]))
	}
	delete(got, "url")
	want := map[string]string{
		"level": "custom", "server_name": "web-1", "transaction": "/checkout", "user": "id:42",
		"browser": "Chrome 120.0", "browser.name": "Chrome", "os": "macOS", "os.name": "macOS",
		"device": "iPhone15,2", "device.family": "iPhone", "mechanism": "django", "handled": "no",
		"customer": "acme", "plan:tier-2.b_x": "pro", strings.Repeat("k", 32): "longest",
	}
	if !maps.Equal(got, want) {
		t.Errorf("tags = %v\nwant   %v", got, want)
	}
	if tags := (&event.Event{}).IndexedTags(); len(tags) != 0 {
		t.Errorf("empty event: %v", tags)
	}
}
