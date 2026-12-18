package sentry

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseEnvelopeFixtures(t *testing.T) {
	types := map[string]bool{}
	for _, f := range loadFixtures(t) {
		if !f.isEnvelope() {
			continue
		}
		t.Run(f.Name, func(t *testing.T) {
			env, err := ParseEnvelope(f.decoded(t))
			if err != nil {
				t.Fatal(err)
			}
			if len(env.Items) == 0 {
				t.Fatal("no items")
			}
			for _, it := range env.Items {
				types[it.Type] = true
				// Every SDK sends JSON payloads except for attachments, which are raw bytes.
				if it.Type != "attachment" && !json.Valid(it.Payload) {
					t.Errorf("%s payload is not JSON: %.80q", it.Type, it.Payload)
				}
			}
		})
	}
	// The recorded SDKs together cover these item types; losing one means the fixtures shrank.
	for _, want := range []string{"event", "attachment", "session", "span", "log"} {
		if !types[want] {
			t.Errorf("no fixture has a %q item", want)
		}
	}
}

func TestParseEnvelope(t *testing.T) {
	type item struct{ typ, payload string }
	tests := map[string]struct {
		body    string
		eventID string
		dsn     string
		items   []item
	}{
		"header only":           {body: `{}`},
		"header only newline":   {body: "{}\n"},
		"no length":             {body: "{\"event_id\":\"abc\"}\n{\"type\":\"event\"}\n{\"message\":\"hi\"}\n", eventID: "abc", items: []item{{"event", `{"message":"hi"}`}}},
		"no trailing newline":   {body: "{}\n{\"type\":\"event\"}\n{\"a\":1}", items: []item{{"event", `{"a":1}`}}},
		"with length":           {body: "{}\n{\"type\":\"attachment\",\"length\":5}\nab\ncd\n", items: []item{{"attachment", "ab\ncd"}}},
		"length at end of body": {body: "{}\n{\"type\":\"attachment\",\"length\":3}\nabc", items: []item{{"attachment", "abc"}}},
		"zero length":           {body: "{}\n{\"type\":\"attachment\",\"length\":0}\n\n{\"type\":\"event\"}\n{}\n", items: []item{{"attachment", ""}, {"event", "{}"}}},
		"empty payload line":    {body: "{}\n{\"type\":\"client_report\"}\n\n", items: []item{{"client_report", ""}}},
		"crlf line endings":     {body: "{}\r\n{\"type\":\"event\"}\r\n{\"a\":1}\r\n", items: []item{{"event", `{"a":1}`}}},
		"blank lines between":   {body: "{}\n\n{\"type\":\"event\"}\n{}\n\n\n{\"type\":\"session\"}\n{}\n", items: []item{{"event", "{}"}, {"session", "{}"}}},
		"dsn in header":         {body: `{"dsn":"https://key@host/1"}`, dsn: "https://key@host/1"},
		"unknown item type":     {body: "{}\n{\"type\":\"something_new\",\"x\":1}\npayload\n", items: []item{{"something_new", "payload"}}},
		"many items":            {body: "{}\n{\"type\":\"event\"}\n{}\n{\"type\":\"attachment\",\"length\":2}\nhi\n{\"type\":\"log\"}\n{}\n", items: []item{{"event", "{}"}, {"attachment", "hi"}, {"log", "{}"}}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			env, err := ParseEnvelope([]byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if env.Header.EventID != tc.eventID || env.Header.DSN != tc.dsn {
				t.Errorf("header = %+v", env.Header)
			}
			got := []item{}
			for _, it := range env.Items {
				got = append(got, item{it.Type, string(it.Payload)})
			}
			if !slices.Equal(got, append([]item{}, tc.items...)) {
				t.Errorf("items = %q, want %q", got, tc.items)
			}
		})
	}
}

func TestParseEnvelopeMalformed(t *testing.T) {
	tests := map[string]string{
		"empty":                     "",
		"header not json":           "hello\n",
		"header is array":           "[]\n",
		"header is null":            "null\n",
		"item header not json":      "{}\nnope\n",
		"item header is string":     "{}\n\"event\"\n{}\n",
		"item without type":         "{}\n{\"length\":2}\nhi\n",
		"length past end":           "{}\n{\"type\":\"attachment\",\"length\":10}\nabc\n",
		"negative length":           "{}\n{\"type\":\"attachment\",\"length\":-1}\nabc\n",
		"payload longer than len":   "{}\n{\"type\":\"attachment\",\"length\":2}\nabc\n",
		"length is not a number":    "{}\n{\"type\":\"attachment\",\"length\":\"2\"}\nab\n",
		"truncated item header":     "{}\n{\"type\":\"ev",
		"header with trailing junk": "{} x\n",
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseEnvelope([]byte(body))
			var me *MalformedError
			if !errors.As(err, &me) || me.Reason == "" {
				t.Fatalf("err = %v, want a MalformedError", err)
			}
		})
	}
}

func FuzzParseEnvelope(f *testing.F) {
	for _, fx := range loadFixtures(f) {
		if fx.isEnvelope() {
			f.Add(fx.decoded(f))
		}
	}
	f.Add([]byte("{}\n{\"type\":\"attachment\",\"length\":3}\nabc"))
	f.Add([]byte("{}\r\n{\"type\":\"event\"}\r\n{}\r\n"))
	f.Fuzz(func(t *testing.T, body []byte) {
		env, err := ParseEnvelope(body)
		if err != nil {
			return
		}
		total := 0
		for _, it := range env.Items {
			if it.Type == "" {
				t.Fatal("item without type")
			}
			total += len(it.Payload)
		}
		if total > len(body) {
			t.Fatalf("payloads hold %d bytes of a %d byte body", total, len(body))
		}
	})
}

func TestNormalizeEventID(t *testing.T) {
	const want = "fc6d8c0c43fc4630ad850ee518f1b9d0"
	for _, in := range []string{want, strings.ToUpper(want), "fc6d8c0c-43fc-4630-ad85-0ee518f1b9d0"} {
		if got, ok := normalizeEventID(in); !ok || got != want {
			t.Errorf("normalizeEventID(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "abc", want + "0", "zc6d8c0c43fc4630ad850ee518f1b9d0"} {
		if got, ok := normalizeEventID(in); ok {
			t.Errorf("normalizeEventID(%q) = %q, want rejected", in, got)
		}
	}
	if id := newEventID(); len(id) != 32 || id == newEventID() {
		t.Errorf("newEventID() = %q", id)
	}
}
