package sentry

import (
	"encoding/json"
	"strings"

	"github.com/traceletsh/tracelet/internal/health"
)

const (
	maxSessionIDLength = 64
	// maxAggregates bounds the minutes one sessions item may report, as SDKs flush every minute.
	maxAggregates = 1000
	maxAggregate  = 1_000_000_000
)

type sessionAttrs struct {
	Release     string `json:"release"`
	Environment string `json:"environment"`
}

type rawSession struct {
	SID     string          `json:"sid"`
	DID     json.RawMessage `json:"did"`
	Started json.RawMessage `json:"started"`
	Status  string          `json:"status"`
	Errors  int64           `json:"errors"`
	Attrs   sessionAttrs    `json:"attrs"`
}

type rawAggregates struct {
	Attrs      sessionAttrs `json:"attrs"`
	Aggregates []struct {
		Started   json.RawMessage `json:"started"`
		DID       json.RawMessage `json:"did"`
		Exited    int64           `json:"exited"`
		Errored   int64           `json:"errored"`
		Abnormal  int64           `json:"abnormal"`
		Unhandled int64           `json:"unhandled"`
		Crashed   int64           `json:"crashed"`
	} `json:"aggregates"`
}

func (a sessionAttrs) scope() (release, environment string, ok bool) {
	release = truncate(strings.TrimSpace(a.Release), maxReleaseLength)
	environment = truncate(strings.TrimSpace(a.Environment), maxEnvironmentLength)
	if environment == "" {
		environment = health.DefaultEnvironment
	}
	return release, environment, release != ""
}

// session reads a session item: one user's visit or app run as it stands. Sessions without a
// release, or that cannot be read, are dropped, as Sentry does.
func session(projectID int64, payload []byte) (health.Report, bool) {
	var raw rawSession
	if json.Unmarshal(payload, &raw) != nil {
		return health.Report{}, false
	}
	release, env, ok := raw.Attrs.scope()
	started, okStarted := parseTimestamp(raw.Started)
	sid := strings.ToLower(strings.TrimSpace(raw.SID))
	if !ok || !okStarted || sid == "" || len(sid) > maxSessionIDLength {
		return health.Report{}, false
	}
	var outcome health.Outcome
	switch strings.ToLower(raw.Status) {
	case "ok", "exited":
		if raw.Errors > 0 {
			outcome = health.Errored
		}
	case "errored":
		outcome = health.Errored
	case "abnormal":
		outcome = health.Abnormal
	case "unhandled":
		outcome = health.Unhandled
	case "crashed":
		outcome = health.Crashed
	default:
		return health.Report{}, false
	}
	return health.Report{
		Kind: health.Session, Release: release, Environment: env, Started: started, SessionID: sid,
		User: health.HashUser(projectID, distinctID(raw.DID)), Outcome: outcome, Count: 1,
	}, true
}

// sessionAggregates reads a sessions item: how many requests a server handled each minute,
// by how they ended.
func sessionAggregates(projectID int64, payload []byte) []health.Report {
	var raw rawAggregates
	if json.Unmarshal(payload, &raw) != nil {
		return nil
	}
	release, env, ok := raw.Attrs.scope()
	if !ok {
		return nil
	}
	var out []health.Report
	for _, a := range raw.Aggregates[:min(len(raw.Aggregates), maxAggregates)] {
		started, ok := parseTimestamp(a.Started)
		if !ok {
			continue
		}
		user := health.HashUser(projectID, distinctID(a.DID))
		for _, c := range []struct {
			outcome health.Outcome
			n       int64
		}{{health.Healthy, a.Exited}, {health.Errored, a.Errored}, {health.Abnormal, a.Abnormal}, {health.Unhandled, a.Unhandled}, {health.Crashed, a.Crashed}} {
			if c.n < 1 || c.n > maxAggregate {
				continue
			}
			out = append(out, health.Report{
				Kind: health.Request, Release: release, Environment: env, Started: started,
				User: user, Outcome: c.outcome, Count: c.n,
			})
		}
	}
	return out
}

// distinctID reads a did, which SDKs send as a string or, from some, a number.
func distinctID(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}
