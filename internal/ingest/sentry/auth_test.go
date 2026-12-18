package sentry

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestKey(t *testing.T) {
	tests := map[string]struct {
		header map[string]string
		query  string
		want   string
	}{
		"x-sentry-auth": {
			header: map[string]string{"X-Sentry-Auth": "Sentry sentry_version=7, sentry_client=sentry.python/3.1.0, sentry_key=abc"},
			want:   "abc",
		},
		"no spaces":         {header: map[string]string{"X-Sentry-Auth": "Sentry sentry_key=abc,sentry_version=7"}, want: "abc"},
		"quoted":            {header: map[string]string{"X-Sentry-Auth": `Sentry sentry_key="abc"`}, want: "abc"},
		"scheme any case":   {header: map[string]string{"X-Sentry-Auth": "sentry sentry_key=abc"}, want: "abc"},
		"authorization":     {header: map[string]string{"Authorization": "Sentry sentry_key=abc"}, want: "abc"},
		"query":             {query: "sentry_key=abc&sentry_version=7", want: "abc"},
		"header over query": {header: map[string]string{"X-Sentry-Auth": "Sentry sentry_key=abc"}, query: "sentry_key=xyz", want: "abc"},
		"bearer ignored":    {header: map[string]string{"Authorization": "Bearer abc"}, want: ""},
		"other scheme then query": {
			header: map[string]string{"Authorization": "Basic abc"},
			query:  "sentry_key=xyz",
			want:   "xyz",
		},
		"no key in header": {header: map[string]string{"X-Sentry-Auth": "Sentry sentry_version=7"}, want: ""},
		"scheme only":      {header: map[string]string{"X-Sentry-Auth": "Sentry"}, want: ""},
		"nothing":          {want: ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/1/envelope/?"+tc.query, nil)
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			if got := requestKey(r); got != tc.want {
				t.Errorf("requestKey = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDSNKey(t *testing.T) {
	tests := map[string]string{
		"https://abc@o1.ingest.example.com/42": "abc",
		"http://abc:secret@localhost:8080/42":  "abc",
		"https://example.com/42":               "",
		"":                                     "",
		"://bad":                               "",
	}
	for dsn, want := range tests {
		if got := dsnKey(dsn); got != want {
			t.Errorf("dsnKey(%q) = %q, want %q", dsn, got, want)
		}
	}
}
