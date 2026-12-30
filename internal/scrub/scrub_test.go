package scrub

import (
	"testing"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/span"
)

func TestSecret(t *testing.T) {
	for _, k := range []string{"password", "DB_PASSWORD", "X-Api-Key", "apiKey", "Authorization", "access_token",
		"Cookie", "set-cookie", "session_id", "client_secret", "X-Auth", "x-csrf-token", "http.request.header.authorization"} {
		if !Secret(k) {
			t.Errorf("%q is not taken for a secret", k)
		}
	}
	for _, k := range []string{"author", "user_agent", "content-type", "order_id", "email", "path"} {
		if Secret(k) {
			t.Errorf("%q is taken for a secret", k)
		}
	}
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"paid with 4111 1111 1111 1111 today": "paid with [Filtered] today",
		"card 4111-1111-1111-1111":            "card [Filtered]",
		"order 1234567890123 shipped":         "order 1234567890123 shipped",
		"short 4111":                          "short 4111",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEvent(t *testing.T) {
	e := &event.Event{
		Message: "charge 4242424242424242 failed",
		Request: &event.Request{
			URL:         "https://shop.example/pay?token=abc&page=2",
			QueryString: "api_key=k&q=shoes",
			Headers:     map[string]string{"Authorization": "Bearer x", "Accept": "text/html"},
			Cookies:     "sid=1",
			Data:        map[string]any{"password": "hunter2", "items": []any{map[string]any{"name": "shoe"}}},
			Env:         map[string]string{"REMOTE_ADDR": "10.0.0.1", "SECRET_KEY": "s"},
		},
		Extra:       map[string]any{"db": map[string]any{"passwd": "p", "host": "db"}, "max_tokens": 512},
		Tags:        map[string]string{"session": "abc", "browser": "Firefox"},
		Breadcrumbs: []event.Breadcrumb{{Message: "card 4111111111111111", Data: map[string]any{"auth": "x"}}},
		Exceptions: []event.Exception{{Value: "no", Stacktrace: &event.Stacktrace{Frames: []event.Frame{
			{Vars: map[string]any{"password": "p", "n": "1"}},
		}}}},
	}
	Event(e)
	r := e.Request
	for name, ok := range map[string]bool{
		"message":      e.Message == "charge [Filtered] failed",
		"url":          r.URL == "https://shop.example/pay?token=%5BFiltered%5D&page=2",
		"query":        r.QueryString == "api_key=%5BFiltered%5D&q=shoes",
		"header":       r.Headers["Authorization"] == Filtered && r.Headers["Accept"] == "text/html",
		"cookies":      r.Cookies == Filtered,
		"data":         r.Data.(map[string]any)["password"] == Filtered,
		"nested data":  r.Data.(map[string]any)["items"].([]any)[0].(map[string]any)["name"] == "shoe",
		"env":          r.Env["SECRET_KEY"] == Filtered && r.Env["REMOTE_ADDR"] == "10.0.0.1",
		"extra":        e.Extra["db"].(map[string]any)["passwd"] == Filtered && e.Extra["db"].(map[string]any)["host"] == "db",
		"numbers kept": e.Extra["max_tokens"] == 512,
		"tags":         e.Tags["session"] == Filtered && e.Tags["browser"] == "Firefox",
		"breadcrumb":   e.Breadcrumbs[0].Message == "card [Filtered]" && e.Breadcrumbs[0].Data["auth"] == Filtered,
		"frame vars":   e.Exceptions[0].Stacktrace.Frames[0].Vars["password"] == Filtered,
		"other vars":   e.Exceptions[0].Stacktrace.Frames[0].Vars["n"] == "1",
	} {
		if !ok {
			t.Errorf("%s not scrubbed as expected: %+v", name, e)
		}
	}
}

func TestSpanAndLog(t *testing.T) {
	s := &span.Span{
		Attributes: map[string]any{"http.request.header.authorization": []any{"Bearer x"}, "gen_ai.usage.input_tokens": int64(10)},
		Events:     []span.Event{{Attributes: map[string]any{"exception.message": "card 4111111111111111"}}},
	}
	Span(s)
	if s.Attributes["http.request.header.authorization"] != Filtered || s.Attributes["gen_ai.usage.input_tokens"] != int64(10) ||
		s.Events[0].Attributes["exception.message"] != "card [Filtered]" {
		t.Errorf("span = %+v", s)
	}
	r := &logs.Record{Body: "login with password", Attributes: map[string]any{"password": "p"}, Resource: map[string]any{"api_key": "k"}}
	Log(r)
	if r.Body != "login with password" || r.Attributes["password"] != Filtered || r.Resource["api_key"] != Filtered {
		t.Errorf("log = %+v", r)
	}
}
