// Package dsn builds the DSNs that Sentry SDKs are configured with:
// scheme://<public key>@host[:port][/path]/<project id>.
package dsn

import (
	"net/url"
	"strconv"
	"strings"
)

// Build returns the DSN for a client key, rooted at the ingest URL.
func Build(ingest *url.URL, publicKey string, projectID int64) string {
	u := url.URL{
		Scheme: ingest.Scheme,
		User:   url.User(publicKey),
		Host:   ingest.Host,
		Path:   strings.TrimRight(ingest.Path, "/") + "/" + strconv.FormatInt(projectID, 10),
	}
	return u.String()
}
