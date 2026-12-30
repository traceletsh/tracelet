package otlp

import (
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/span"
)

// logExport is what one export of log records carried.
type logExport struct {
	records []logs.Record
	// errors are the events made of error records that carry an exception.
	errors []*event.Event
	// rejected counts records over the limit of one export.
	rejected int64
}

// readLogs converts an export's log records, up to maxRecords of them.
func readLogs(resourceLogs []*logspb.ResourceLogs, received time.Time, limits logs.Limits, maxRecords int) *logExport {
	x := &logExport{}
	seen := map[string]bool{}
	for _, rl := range resourceLogs {
		res := readResource(rl.GetResource().GetAttributes())
		for _, sl := range rl.GetScopeLogs() {
			for _, lr := range sl.GetLogRecords() {
				if len(x.records) >= maxRecords {
					x.rejected++
					continue
				}
				r := readLog(lr, sl.GetScope(), res, received, limits)
				x.records = append(x.records, r)
				if len(x.errors) < maxFailures && r.Severity >= logs.LevelError.Severity() && carriesException(lr) {
					if e := logError(lr, r, res); !seen[e.EventID] {
						seen[e.EventID] = true
						x.errors = append(x.errors, e)
					}
				}
			}
		}
	}
	return x
}

func readLog(lr *logspb.LogRecord, scope *commonpb.InstrumentationScope, res *resource, received time.Time, limits logs.Limits) logs.Record {
	r := logs.Record{
		Body:         body(lr.GetBody(), limits.MaxBodySize),
		SeverityText: clip(strings.TrimSpace(lr.GetSeverityText()), maxShortLength),
		Service:      res.service,
		Release:      res.release,
		Environment:  res.environment,
		Logger:       clip(scope.GetName(), maxShortLength),
		Attributes:   attributes(lr.GetAttributes(), maxValueLength),
		Resource:     nonEmpty(res.attributes),
		Source:       logs.SourceOTLP,
	}
	t, ok := unixNano(lr.GetTimeUnixNano())
	if !ok {
		t, _ = unixNano(lr.GetObservedTimeUnixNano())
	}
	r.Time = logs.TimeOf(t, received)
	r.TraceID, _ = span.TraceID(hex.EncodeToString(lr.GetTraceId()))
	r.SpanID, _ = span.SpanID(hex.EncodeToString(lr.GetSpanId()))
	r.Severity = severity(int(lr.GetSeverityNumber()), r.SeverityText)
	r.Pattern = logs.PatternOf(r.Body)
	if name := strings.TrimSpace(lr.GetEventName()); name != "" {
		r.Attributes["event.name"] = clip(name, maxValueLength)
	}
	if v := scope.GetVersion(); v != "" {
		r.Attributes["otel.scope.version"] = clip(v, maxValueLength)
	}
	limits.KeepAttributes(r.Attributes)
	r.Attributes = nonEmpty(r.Attributes)
	return r
}

// severity is the record's severity number; loggers that leave it unset may still name the
// level in the text.
func severity(number int, text string) int {
	if number >= 1 && number <= 24 {
		return number
	}
	if l, ok := logs.ParseLevel(text); ok {
		return l.Severity()
	}
	return logs.LevelInfo.Severity()
}

// body is the record's message. A body that is not a string, such as a map a structured logger
// sent, is kept as JSON.
func body(v *commonpb.AnyValue, limit int) string {
	if s, ok := v.GetValue().(*commonpb.AnyValue_StringValue); ok {
		return clip(s.StringValue, limit)
	}
	x, ok := value(v, limit, 0)
	if !ok {
		return ""
	}
	b, err := json.Marshal(x)
	if err != nil {
		return ""
	}
	return clip(string(b), limit)
}

func carriesException(lr *logspb.LogRecord) bool {
	for _, kv := range lr.GetAttributes() {
		switch kv.GetKey() {
		case "exception.type", "exception.message", "exception.stacktrace":
			if kv.GetValue().GetStringValue() != "" {
				return true
			}
		}
	}
	return false
}

// logError is the error event of a record that carries an exception, as loggers write one
// when told to log an error with it. In a trace it is the same event as the span's recording
// of the exception, if the span recorded it too.
func logError(lr *logspb.LogRecord, r logs.Record, res *resource) *event.Event {
	chain, stack, extra := readException(attributes(lr.GetAttributes(), maxStackLength), res)
	e := errorEvent(res, r.Time, chain, stack, extra)
	if r.Level() == logs.LevelFatal {
		e.Level = event.LevelFatal
	}
	e.Logger = r.Logger
	e.Message = r.Body
	e.TraceID, e.SpanID = r.TraceID, r.SpanID
	if r.TraceID != "" {
		e.EventID = failureID(r.TraceID, chain)
	} else {
		root := chain[0]
		e.EventID = hashID("log", strconv.FormatInt(r.Time.UnixNano(), 10), r.Logger, r.Body, root.Type, root.Value)
	}
	return e
}
