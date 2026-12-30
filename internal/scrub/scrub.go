// Package scrub takes secrets out of what clients send, before Tracelet stores it: values under
// keys that name a secret, such as passwords, tokens and cookies, and card numbers anywhere in
// text. It works on Tracelet's own models, so every protocol is scrubbed alike.
package scrub

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/span"
)

// Filtered replaces what was taken out, so readers see that something was there.
const Filtered = "[Filtered]"

// secretWords are parts of a key that mark its value as a secret, matched without case or
// separators, so "X-Api-Key", "api_key" and "apiKey" are all caught.
var secretWords = []string{
	"password", "passwd", "secret", "token", "apikey", "credential", "session", "cookie",
	"privatekey", "csrf", "xsrf", "jwt", "bearer", "signature", "authorization", "authentication",
}

// Secret reports whether a key names a secret.
func Secret(key string) bool {
	k := strings.Map(func(r rune) rune {
		switch r {
		case '-', '_', '.', ' ':
			return -1
		}
		return r
	}, strings.ToLower(key))
	for _, w := range secretWords {
		if strings.Contains(k, w) {
			return true
		}
	}
	// "auth" alone, as in X-Auth or auth_header, but not "author".
	return strings.Contains(strings.ReplaceAll(k, "author", ""), "auth")
}

// cardNumber finds 13 to 19 digits, maybe grouped by spaces or dashes; Luhn's check tells card
// numbers from other long numbers.
var cardNumber = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)

// Text replaces the card numbers in s.
func Text(s string) string {
	if len(s) < 13 {
		return s
	}
	return cardNumber.ReplaceAllStringFunc(s, func(m string) string {
		if luhn(m) {
			return Filtered
		}
		return m
	})
}

func luhn(s string) bool {
	sum, double := 0, false
	for i := len(s) - 1; i >= 0; i-- {
		c := s[i]
		if c < '0' || c > '9' {
			continue
		}
		d := int(c - '0')
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// value scrubs v, which was decoded from JSON or OTLP: maps by their keys, text for card
// numbers. Numbers and booleans under a secret key are kept, as a count of tokens is no secret.
func value(v any) any {
	switch v := v.(type) {
	case map[string]any:
		Map(v)
		return v
	case []any:
		for i := range v {
			v[i] = value(v[i])
		}
		return v
	case string:
		return Text(v)
	}
	return v
}

// Map scrubs the values of m in place.
func Map(m map[string]any) {
	for k, v := range m {
		if Secret(k) && hasText(v) {
			m[k] = Filtered
			continue
		}
		m[k] = value(v)
	}
}

func hasText(v any) bool {
	switch v := v.(type) {
	case string:
		return v != ""
	case map[string]any, []any:
		return true
	case []string:
		return len(v) > 0
	}
	return false
}

func stringMap(m map[string]string) {
	for k, v := range m {
		if Secret(k) {
			m[k] = Filtered
		} else {
			m[k] = Text(v)
		}
	}
}

// query scrubs a query string's secret parameters, keeping how it was written otherwise.
func query(q string) string {
	if q == "" {
		return q
	}
	parts := strings.Split(q, "&")
	for i, p := range parts {
		name, _, ok := strings.Cut(p, "=")
		if key, err := url.QueryUnescape(name); ok && err == nil && Secret(key) {
			parts[i] = name + "=" + url.QueryEscape(Filtered)
		} else {
			parts[i] = Text(p)
		}
	}
	return strings.Join(parts, "&")
}

func urlQuery(u string) string {
	base, q, ok := strings.Cut(u, "?")
	if !ok {
		return u
	}
	return base + "?" + query(q)
}

// Event scrubs an error or message event in place.
func Event(e *event.Event) {
	e.Message = Text(e.Message)
	for i := range e.Exceptions {
		x := &e.Exceptions[i]
		x.Value = Text(x.Value)
		if x.Stacktrace != nil {
			frames(x.Stacktrace.Frames)
		}
	}
	if e.Stacktrace != nil {
		frames(e.Stacktrace.Frames)
	}
	if r := e.Request; r != nil {
		r.URL = urlQuery(r.URL)
		r.QueryString = query(r.QueryString)
		stringMap(r.Headers)
		if r.Cookies != "" {
			r.Cookies = Filtered
		}
		r.Data = value(r.Data)
		stringMap(r.Env)
	}
	if e.User != nil {
		Map(e.User.Data)
	}
	stringMap(e.Tags)
	Map(e.Contexts)
	Map(e.Extra)
	for i := range e.Breadcrumbs {
		b := &e.Breadcrumbs[i]
		b.Message = Text(b.Message)
		Map(b.Data)
	}
}

func frames(fs []event.Frame) {
	for i := range fs {
		Map(fs[i].Vars)
	}
}

// Span scrubs a span's attributes in place.
func Span(s *span.Span) {
	Map(s.Attributes)
	Map(s.Resource)
	for i := range s.Events {
		Map(s.Events[i].Attributes)
	}
	for i := range s.Links {
		Map(s.Links[i].Attributes)
	}
}

// Log scrubs a log record in place.
func Log(r *logs.Record) {
	r.Body = Text(r.Body)
	Map(r.Attributes)
	Map(r.Resource)
}
