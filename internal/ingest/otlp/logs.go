package otlp

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"

	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/span"
)

// readLogs converts an export's log records, up to maxRecords of them. It also returns how many
// were left out.
func readLogs(resourceLogs []*logspb.ResourceLogs, received time.Time, limits logs.Limits, maxRecords int) ([]logs.Record, int64) {
	var (
		out      []logs.Record
		rejected int64
	)
	for _, rl := range resourceLogs {
		res := readResource(rl.GetResource().GetAttributes())
		for _, sl := range rl.GetScopeLogs() {
			for _, lr := range sl.GetLogRecords() {
				if len(out) >= maxRecords {
					rejected++
					continue
				}
				out = append(out, readLog(lr, sl.GetScope(), res, received, limits))
			}
		}
	}
	return out, rejected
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
