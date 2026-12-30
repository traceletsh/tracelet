// Package health measures how releases behave in use: how many sessions and requests ended
// in an error or a crash, and how many users that touched. Reports come from any protocol;
// ingest adapters turn what an SDK sends into a Report.
package health

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

// Kind is what a report counts.
type Kind string

const (
	// Session is one user's visit or run of an app, such as a page load.
	Session Kind = "session"
	// Request is one request a server handled.
	Request Kind = "request"
)

// Outcome is how a session or request ended. Outcomes are ordered by severity, so a session
// that reports several keeps the worst.
type Outcome int

const (
	Healthy Outcome = iota
	// Errored had errors that were handled.
	Errored
	// Abnormal ended without the app reporting why, such as a mobile app being killed.
	Abnormal
	// Unhandled hit an error nothing caught, though the app kept running.
	Unhandled
	Crashed
)

// Outcomes lists every outcome, least severe first.
var Outcomes = []Outcome{Healthy, Errored, Abnormal, Unhandled, Crashed}

var outcomeNames = map[Outcome]string{
	Healthy: "healthy", Errored: "errored", Abnormal: "abnormal", Unhandled: "unhandled", Crashed: "crashed",
}

func (o Outcome) String() string { return outcomeNames[o] }

// Failed reports whether the outcome counts against a release's crash-free rate.
func (o Outcome) Failed() bool { return o >= Unhandled }

const (
	DefaultEnvironment = "production"
	// MaxAge and MaxSkew bound when a reported session may have started, as Sentry's relay
	// does: older reports would rewrite settled numbers, newer ones come from a wrong clock.
	MaxAge  = 5 * 24 * time.Hour
	MaxSkew = time.Hour
)

// Report is one observation: a session as it stands now, or a count of sessions or requests
// that started in one minute and ended alike.
type Report struct {
	Kind        Kind
	Release     string
	Environment string
	Started     time.Time
	// SessionID identifies a session that may report again as it goes on; empty for counts.
	SessionID string
	// User is a hash of who the session belongs to; empty when unknown.
	User    string
	Outcome Outcome
	// Count is how many sessions or requests the report stands for; 1 for a session.
	Count int64
}

// Fresh reports whether a report started recently enough to count.
func (r Report) Fresh(now time.Time) bool {
	return !r.Started.Before(now.Add(-MaxAge)) && !r.Started.After(now.Add(MaxSkew))
}

// HashUser keeps who a user is out of storage while still telling users apart within a project.
func HashUser(projectID int64, id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strconv.FormatInt(projectID, 10) + ":" + id))
	return hex.EncodeToString(sum[:16])
}
