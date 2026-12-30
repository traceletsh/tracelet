// Package logs is Tracelet's model of a log record. It follows OpenTelemetry's log record, so
// logs from Sentry SDKs and from OTLP are stored and shown alike.
package logs

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Level groups severities as OpenTelemetry does: each level spans four severity numbers.
type Level string

const (
	LevelTrace Level = "trace"
	LevelDebug Level = "debug"
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
	LevelFatal Level = "fatal"
)

// Levels lists the levels from least to most severe.
var Levels = []Level{LevelTrace, LevelDebug, LevelInfo, LevelWarn, LevelError, LevelFatal}

// Severity is the lowest severity number of the level, or 0 for an unknown level.
func (l Level) Severity() int {
	for i, v := range Levels {
		if v == l {
			return i*4 + 1
		}
	}
	return 0
}

// LevelOf returns the level a severity number belongs to. Numbers outside 1-24 count as info.
func LevelOf(severity int) Level {
	if severity < 1 || severity > 24 {
		return LevelInfo
	}
	return Levels[(severity-1)/4]
}

// ParseLevel reads a level name as loggers write it, such as "warning" or "CRITICAL".
func ParseLevel(name string) (Level, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "trace":
		return LevelTrace, true
	case "debug":
		return LevelDebug, true
	case "info", "log", "notice":
		return LevelInfo, true
	case "warn", "warning":
		return LevelWarn, true
	case "error", "err":
		return LevelError, true
	case "fatal", "critical", "crit", "emergency", "alert":
		return LevelFatal, true
	}
	return "", false
}

// Source names the protocol a record arrived in.
type Source string

const (
	SourceSentry Source = "sentry"
	SourceOTLP   Source = "otlp"
)

type Record struct {
	Time    time.Time
	TraceID string
	SpanID  string
	// Severity is OpenTelemetry's severity number, 1 to 24.
	Severity int
	// SeverityText is the level as the logger named it.
	SeverityText string
	Body         string
	// Template is the message before its parameters were filled in, when the logger kept it.
	Template string
	// Pattern groups records with the same message: the template, else the body with numbers
	// and IDs taken out.
	Pattern     string
	Service     string
	Release     string
	Environment string
	// Logger names what wrote the record, such as a Python logger or an OTel scope.
	Logger     string
	Attributes map[string]any
	// Resource describes what sent the record, such as its SDK, host and runtime.
	Resource map[string]any
	Source   Source
}

// maxClockSkew is how far ahead of the server a record's time may be before the time it arrived
// is used instead.
const maxClockSkew = time.Hour

// TimeOf is when a record was written: t, unless it is unset or too far ahead of received.
func TimeOf(t, received time.Time) time.Time {
	if t.IsZero() || !t.Before(received.Add(maxClockSkew)) {
		return received
	}
	return t
}

// Limits bounds what is kept of each record.
type Limits struct {
	MaxBodySize   int
	MaxAttributes int
}

// KeepAttributes drops the attributes past the limit, keeping the first by name so the same
// record always keeps the same ones.
func (l Limits) KeepAttributes(attrs map[string]any) {
	if l.MaxAttributes <= 0 || len(attrs) <= l.MaxAttributes {
		return
	}
	keys := slices.Sorted(maps.Keys(attrs))
	for _, k := range keys[l.MaxAttributes:] {
		delete(attrs, k)
	}
}

// Level is the record's level, from its severity.
func (r Record) Level() Level { return LevelOf(r.Severity) }

// MaxPatternLength bounds a pattern, so a long message still groups by its start.
const MaxPatternLength = 200

var variable = regexp.MustCompile(
	`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}` +
		`|\b[0-9a-fA-F]*[0-9][0-9a-fA-F]*[a-fA-F][0-9a-fA-F]*\b` +
		`|\b[0-9a-fA-F]*[a-fA-F][0-9a-fA-F]*[0-9][0-9a-fA-F]*\b` +
		`|\d+(?:\.\d+)*`)

var spaces = regexp.MustCompile(`\s+`)

// PatternOf returns the pattern of a message without a template: numbers, UUIDs and hex IDs
// become {}, so "order 42 failed" and "order 43 failed" group together.
func PatternOf(body string) string {
	p := spaces.ReplaceAllString(strings.TrimSpace(body), " ")
	p = variable.ReplaceAllStringFunc(p, func(m string) string {
		// Short words of hex letters with a digit, such as "a1", are kept: they are rarely IDs.
		if len(m) < 6 && !isDigits(m) {
			return m
		}
		return "{}"
	})
	return truncate(p, MaxPatternLength)
}

func isDigits(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return s != ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !isRuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
