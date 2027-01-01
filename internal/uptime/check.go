// Package uptime holds uptime checks: a URL Tracelet requests on an interval, what counts as
// the URL being up, and the issue raised when it goes down.
package uptime

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/netguard"
)

const (
	DefaultInterval    = time.Minute
	DefaultTimeout     = 10 * time.Second
	DefaultMethod      = "GET"
	DefaultEnvironment = "production"
	// A single failed request is often a blip, so a check waits for a second one before it
	// reports the URL down.
	DefaultFailureThreshold  = 2
	DefaultRecoveryThreshold = 1

	MinInterval     = 30 * time.Second
	MaxInterval     = 24 * time.Hour
	MaxTimeout      = time.Minute
	MaxNameLength   = 64
	MaxURLLength    = 2048
	MaxBodyContains = 200
	MaxThreshold    = monitor.MaxThreshold
)

// DefaultStatuses are the responses that count as up.
var DefaultStatuses = Statuses{{200, 299}}

// Check is a URL and the rules its responses are judged by.
type Check struct {
	ID        int64
	ProjectID int64
	Name      string
	URL       string
	Method    string
	Interval  time.Duration
	Timeout   time.Duration
	Statuses  Statuses
	// BodyContains, when set, is text the response body must contain.
	BodyContains string
	// Environment is the environment the issues a check raises are in.
	Environment string
	// TraceRequests sends trace headers, so the request shows as a trace in a service that
	// continues traces it is sent.
	TraceRequests bool
	monitor.Rules
	Paused    bool
	CreatedAt time.Time
}

// New returns a check of rawURL with default settings.
func New(projectID int64, rawURL string, now time.Time) Check {
	return Check{
		ProjectID: projectID, URL: rawURL, Method: DefaultMethod, Interval: DefaultInterval, Timeout: DefaultTimeout,
		Statuses: DefaultStatuses, Environment: DefaultEnvironment, CreatedAt: now,
		Rules: monitor.Rules{FailureThreshold: DefaultFailureThreshold, RecoveryThreshold: DefaultRecoveryThreshold},
	}
}

// Invalid is a setting's problem, worded for whoever entered it.
type Invalid string

func (e Invalid) Error() string { return string(e) }

// ParseURL checks that s is an http or https URL a check can request. Without allowPrivate a
// host written as a private address is refused; names are checked when they are resolved.
func ParseURL(s string, allowPrivate bool) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", Invalid("Enter a URL.")
	}
	if len(s) > MaxURLLength {
		return "", Invalid(fmt.Sprintf("Must be at most %d characters.", MaxURLLength))
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", Invalid("Enter an http or https URL, such as https://example.com/health.")
	}
	if u.User != nil {
		return "", Invalid("Remove the user name and password from the URL.")
	}
	if !allowPrivate && !publicHost(u.Hostname()) {
		return "", Invalid("This server does not check private addresses.")
	}
	u.Fragment = ""
	return u.String(), nil
}

func publicHost(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return err != nil || netguard.IsPublic(ip)
}

// Range is an inclusive range of HTTP status codes.
type Range struct{ From, To int }

// Statuses are the status codes a response may have for the URL to count as up.
type Statuses []Range

// ParseStatuses reads codes and ranges separated by commas, such as "200-299, 301".
func ParseStatuses(s string) (Statuses, error) {
	var out Statuses
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		from, to, isRange := strings.Cut(part, "-")
		lo, err := statusCode(from)
		if err != nil {
			return nil, err
		}
		hi := lo
		if isRange {
			if hi, err = statusCode(to); err != nil {
				return nil, err
			}
		}
		if hi < lo {
			return nil, fmt.Errorf("range %s ends before it starts", part)
		}
		out = append(out, Range{lo, hi})
	}
	if len(out) == 0 {
		return nil, errors.New("no status codes")
	}
	return out, nil
}

func statusCode(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 100 || n > 599 {
		return 0, fmt.Errorf("%q is not a status code", s)
	}
	return n, nil
}

func (s Statuses) Match(code int) bool {
	for _, r := range s {
		if code >= r.From && code <= r.To {
			return true
		}
	}
	return false
}

func (s Statuses) String() string {
	parts := make([]string, len(s))
	for i, r := range s {
		parts[i] = strconv.Itoa(r.From)
		if r.To != r.From {
			parts[i] += "-" + strconv.Itoa(r.To)
		}
	}
	return strings.Join(parts, ", ")
}
