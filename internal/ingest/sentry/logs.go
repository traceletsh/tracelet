package sentry

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/span"
)

const (
	// maxLogRecords bounds the records read of one log item; SDKs send at most 100.
	maxLogRecords = 1000
	// maxLogSkew is how far ahead of the server a record's time may be before the time it
	// arrived is used instead.
	maxLogSkew = time.Hour
)

// LogLimits bounds what is kept of each log record.
type LogLimits struct {
	MaxBodySize   int
	MaxAttributes int
}

type rawLog struct {
	Timestamp      json.RawMessage            `json:"timestamp"`
	TraceID        string                     `json:"trace_id"`
	SpanID         string                     `json:"span_id"`
	Level          string                     `json:"level"`
	Body           flexString                 `json:"body"`
	SeverityNumber json.Number                `json:"severity_number"`
	Attributes     map[string]json.RawMessage `json:"attributes"`
}

// logItems reads a log item: a batch of records. Records it cannot read are dropped.
func logItems(payload []byte, received time.Time, limits LogLimits) []logs.Record {
	var batch struct {
		Items []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(payload, &batch) != nil {
		return nil
	}
	out := make([]logs.Record, 0, min(len(batch.Items), maxLogRecords))
	for _, raw := range batch.Items[:min(len(batch.Items), maxLogRecords)] {
		var l rawLog
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		out = append(out, l.convert(received, limits))
	}
	return out
}

func (l rawLog) convert(received time.Time, limits LogLimits) logs.Record {
	attrs := typedAttributes(l.Attributes)
	r := logs.Record{
		Body:         truncate(string(l.Body), limits.MaxBodySize),
		SeverityText: truncate(strings.TrimSpace(l.Level), maxShortLength),
		Template:     truncate(stringAttribute(attrs, "sentry.message.template"), limits.MaxBodySize),
		Release:      truncate(stringAttribute(attrs, "sentry.release"), maxShortLength),
		Environment:  truncate(stringAttribute(attrs, "sentry.environment"), maxShortLength),
		Logger:       truncate(stringAttribute(attrs, "logger.name"), maxShortLength),
		Service:      truncate(stringAttribute(attrs, "service.name"), maxShortLength),
		Source:       logs.SourceSentry,
	}
	r.Time = received
	if t, ok := parseTimestamp(l.Timestamp); ok && t.Before(received.Add(maxLogSkew)) {
		r.Time = t
	}
	r.TraceID, _ = span.TraceID(l.TraceID)
	r.SpanID = validSpanID(l.SpanID)
	if r.SpanID == "" {
		r.SpanID = validSpanID(stringAttribute(attrs, "sentry.trace.parent_span_id"))
	}
	r.Severity = severity(l.SeverityNumber, attrs["sentry.severity_number"], l.Level)
	r.Pattern = r.Template
	if r.Pattern == "" {
		r.Pattern = logs.PatternOf(r.Body)
	} else if len(r.Pattern) > logs.MaxPatternLength {
		r.Pattern = truncate(r.Pattern, logs.MaxPatternLength)
	}
	r.Attributes = logAttributes(attrs, limits.MaxAttributes)
	return r
}

// severity is the record's severity number, or the lowest of its level when the SDK sent none.
func severity(number json.Number, attr any, level string) int {
	for _, v := range []any{number, attr} {
		if n, ok := v.(json.Number); ok && n != "" {
			if i, err := strconv.Atoi(n.String()); err == nil && i >= 1 && i <= 24 {
				return i
			}
		}
	}
	if l, ok := logs.ParseLevel(level); ok {
		return l.Severity()
	}
	return logs.LevelInfo.Severity()
}

// logAttributes keeps what the user's code added, without what the columns hold or Sentry's
// own bookkeeping. Message parameters and the host lose their Sentry prefix, as they are not
// Sentry's; the Go SDK names them sentry.message.parameters.* and sentry.server.address.
func logAttributes(attrs map[string]any, limit int) map[string]any {
	out := map[string]any{}
	for k, v := range attrs {
		switch {
		case strings.HasPrefix(k, "sentry.message.parameter."):
			out[strings.TrimPrefix(k, "sentry.")] = v
		case strings.HasPrefix(k, "sentry.message.parameters."):
			out["message.parameter."+strings.TrimPrefix(k, "sentry.message.parameters.")] = v
		case k == "sentry.server.address":
			if _, ok := attrs["server.address"]; !ok {
				out["server.address"] = v
			}
		case strings.HasPrefix(k, "sentry."), k == "logger.name", k == "service.name":
		default:
			out[k] = v
		}
	}
	if limit > 0 && len(out) > limit {
		keys := make([]string, 0, len(out))
		for k := range out {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys[limit:] {
			delete(out, k)
		}
	}
	return nonEmpty(out)
}
