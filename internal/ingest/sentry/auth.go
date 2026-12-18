package sentry

import (
	"net/http"
	"net/url"
	"strings"
)

// Public keys we issue are 32 hex characters; anything much longer is not worth a lookup.
const maxKeyLength = 64

// requestKey finds the client key where SDKs put it: the X-Sentry-Auth header (server SDKs),
// an Authorization header in the same format, or the sentry_key query parameter (browser SDKs,
// which avoid custom headers so that no CORS preflight is needed).
func requestKey(r *http.Request) string {
	for _, h := range []string{r.Header.Get("X-Sentry-Auth"), r.Header.Get("Authorization")} {
		if k := authHeaderKey(h); k != "" {
			return k
		}
	}
	return r.URL.Query().Get("sentry_key")
}

// authHeaderKey reads sentry_key from "Sentry sentry_version=7, sentry_key=abc, ...".
func authHeaderKey(h string) string {
	h = strings.TrimSpace(h)
	scheme, params, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "sentry") {
		return ""
	}
	for part := range strings.SplitSeq(params, ",") {
		name, value, ok := strings.Cut(part, "=")
		if ok && strings.TrimSpace(name) == "sentry_key" {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}

// dsnKey reads the public key from a DSN, which envelopes may carry in their header.
func dsnKey(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.User == nil {
		return ""
	}
	return u.User.Username()
}
