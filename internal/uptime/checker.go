package uptime

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/traceletsh/tracelet/internal/netguard"
	"github.com/traceletsh/tracelet/internal/version"
)

// Reason is why a request counted as down.
type Reason string

const (
	ReasonTimeout    Reason = "timeout"
	ReasonDNS        Reason = "dns"
	ReasonTLS        Reason = "tls"
	ReasonConnection Reason = "connection"
	ReasonStatus     Reason = "status"
	ReasonContent    Reason = "content"
	// ReasonBlocked is a URL that resolved to a private address, which this server does not
	// request.
	ReasonBlocked Reason = "blocked"
)

const (
	// maxBody is how much of a body is read to look for the text a check expects.
	maxBody      = 64 << 10
	maxRedirects = 5
)

// Result is what one request found.
type Result struct {
	At time.Time
	OK bool
	// StatusCode is 0 when no response arrived.
	StatusCode int
	Duration   time.Duration
	Reason     Reason
	// Detail says what went wrong, for people.
	Detail  string
	TraceID string
	// CertExpiresAt is when the certificate of an https URL expires.
	CertExpiresAt time.Time
}

var (
	errBlocked          = errors.New("blocked address")
	errTooManyRedirects = errors.New("too many redirects")
)

// Checker requests the URLs of checks.
type Checker struct {
	client *http.Client
	now    func() time.Time
}

// NewChecker returns a checker. Without allowPrivate it refuses to connect to loopback and
// private addresses, after redirects too.
func NewChecker(allowPrivate bool) *Checker {
	dialer := &net.Dialer{}
	transport := &http.Transport{
		DialContext:       dialer.DialContext,
		ForceAttemptHTTP2: true,
		// Each request connects anew, so a check measures and tests DNS, the connection and
		// TLS every time rather than reusing a connection that hides a broken one.
		DisableKeepAlives:  true,
		DisableCompression: true,
	}
	if allowPrivate {
		transport.Proxy = http.ProxyFromEnvironment
	} else {
		dialer.Control = netguard.Control(errBlocked)
	}
	return &Checker{
		now: time.Now,
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return errTooManyRedirects
				}
				return nil
			},
		},
	}
}

// Run requests the check's URL once and judges the response.
func (c *Checker) Run(ctx context.Context, check Check) Result {
	ctx, cancel := context.WithTimeout(ctx, check.Timeout)
	defer cancel()
	res := Result{At: c.now()}
	req, err := http.NewRequestWithContext(ctx, check.Method, check.URL, nil)
	if err != nil {
		res.Reason, res.Detail = ReasonConnection, "The URL cannot be requested."
		return res
	}
	req.Header.Set("User-Agent", "Tracelet-Uptime/"+version.Version)
	if check.TraceRequests {
		res.TraceID = traceHeaders(req.Header)
	}
	start := time.Now()
	resp, err := c.client.Do(req)
	if err != nil {
		res.Duration = time.Since(start)
		res.Reason, res.Detail = classify(err, check.Timeout)
		return res
	}
	defer func() { _ = resp.Body.Close() }()
	var body []byte
	if check.BodyContains != "" {
		body, err = io.ReadAll(io.LimitReader(resp.Body, maxBody))
	}
	res.Duration = time.Since(start)
	res.StatusCode = resp.StatusCode
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		res.CertExpiresAt = resp.TLS.PeerCertificates[0].NotAfter.UTC()
	}
	switch {
	case !check.Statuses.Match(resp.StatusCode):
		res.Reason = ReasonStatus
		res.Detail = fmt.Sprintf("Responded %d; expected %s.", resp.StatusCode, check.Statuses)
	case err != nil:
		res.Reason, res.Detail = classify(err, check.Timeout)
	case check.BodyContains != "" && !bytes.Contains(body, []byte(check.BodyContains)):
		res.Reason = ReasonContent
		res.Detail = fmt.Sprintf("The response does not contain %q.", check.BodyContains)
	default:
		res.OK = true
	}
	return res
}

func classify(err error, timeout time.Duration) (Reason, string) {
	var (
		dns      *net.DNSError
		netErr   net.Error
		verify   *tls.CertificateVerificationError
		hostname x509.HostnameError
		record   tls.RecordHeaderError
		alert    tls.AlertError
	)
	switch {
	case errors.Is(err, errBlocked):
		return ReasonBlocked, "The URL leads to a private address, which this server does not check."
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return ReasonDNS, fmt.Sprintf("The name %s does not exist.", dns.Name)
		}
		return ReasonDNS, fmt.Sprintf("Looking up %s failed.", dns.Name)
	case errors.As(err, &verify), errors.As(err, &hostname):
		return ReasonTLS, "The certificate is not valid: " + certProblem(err)
	case errors.As(err, &record), errors.As(err, &alert):
		return ReasonTLS, "The TLS handshake failed."
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return ReasonTimeout, fmt.Sprintf("No response within %s.", timeout)
	case errors.Is(err, errTooManyRedirects):
		return ReasonConnection, fmt.Sprintf("Redirected more than %d times.", maxRedirects)
	}
	return ReasonConnection, "The connection failed."
}

func certProblem(err error) string {
	var (
		unknown  x509.UnknownAuthorityError
		invalid  x509.CertificateInvalidError
		hostname x509.HostnameError
	)
	switch {
	case errors.As(err, &hostname):
		return "it is for another name."
	case errors.As(err, &unknown):
		return "it is not signed by a trusted authority."
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "it has expired or is not valid yet."
	}
	return "it could not be verified."
}

// traceHeaders starts a trace for the request, in the W3C and Sentry formats, and returns its
// ID. The trace is sampled, so a service that continues it records it.
func traceHeaders(h http.Header) string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	trace, span := hex.EncodeToString(b[:16]), hex.EncodeToString(b[16:])
	h.Set("traceparent", "00-"+trace+"-"+span+"-01")
	h.Set("sentry-trace", trace+"-"+span+"-1")
	return trace
}
