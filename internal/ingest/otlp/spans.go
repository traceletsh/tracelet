package otlp

import (
	"encoding/base64"
	"encoding/hex"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/traceletsh/tracelet/internal/span"
)

const (
	maxNameLength  = 2048
	maxKeyLength   = 256
	maxValueLength = 4096
	maxAttributes  = 256
	maxArrayValues = 64
	maxMapDepth    = 4
	maxEvents      = 128
	maxLinks       = 128
	maxShortLength = 200
)

// Span flags: bit 8 says whether the parent's remoteness is known, bit 9 that it is remote.
const (
	flagRemoteKnown = 1 << 8
	flagRemote      = 1 << 9
)

// resource is what sent a batch of spans, read once for all of them.
type resource struct {
	service, release, environment string
	// language is telemetry.sdk.language, which tells how its stack traces are written.
	language   string
	attributes map[string]any
}

// promotedResource are the resource attributes the span columns hold.
var promotedResource = map[string]bool{
	"service.name": true, "service.version": true, "deployment.environment.name": true, "deployment.environment": true,
}

func readResource(attrs []*commonpb.KeyValue) *resource {
	all := attributes(attrs, maxValueLength)
	r := &resource{
		service:     clip(stringAttr(all, "service.name"), maxShortLength),
		release:     clip(stringAttr(all, "service.version"), maxShortLength),
		environment: clip(firstNonEmpty(stringAttr(all, "deployment.environment.name"), stringAttr(all, "deployment.environment")), 64),
		language:    stringAttr(all, "telemetry.sdk.language"),
		attributes:  map[string]any{},
	}
	// SDKs name a service they were not told the name of "unknown_service" or
	// "unknown_service:<process>", which says nothing.
	if strings.HasPrefix(r.service, "unknown_service") {
		r.service = ""
	}
	for k, v := range all {
		if !promotedResource[k] {
			r.attributes[k] = v
		}
	}
	return r
}

// readSpan converts one span. It reports false for a span without valid IDs or start time.
func readSpan(s *tracepb.Span, scope *commonpb.InstrumentationScope, res *resource) (sp span.Span, ok bool) {
	traceID, ok := span.TraceID(hex.EncodeToString(s.GetTraceId()))
	if !ok {
		return span.Span{}, false
	}
	spanID, validID := span.SpanID(hex.EncodeToString(s.GetSpanId()))
	start, ok := unixNano(s.GetStartTimeUnixNano())
	if !ok || !validID {
		return span.Span{}, false
	}
	parent, _ := span.SpanID(hex.EncodeToString(s.GetParentSpanId()))
	out := span.Span{
		TraceID:      traceID,
		SpanID:       spanID,
		ParentSpanID: parent,
		Name:         clip(s.GetName(), maxNameLength),
		Kind:         kindOf(s.GetKind()),
		Start:        start,
		Service:      res.service,
		Release:      res.release,
		Environment:  res.environment,
		Attributes:   attributes(s.GetAttributes(), maxValueLength),
		Source:       span.SourceOTLP,
	}
	if end, ok := unixNano(s.GetEndTimeUnixNano()); ok && end.After(start) {
		out.Duration = end.Sub(start)
	}
	if out.Name == "" {
		out.Name = "span"
	}
	switch s.GetStatus().GetCode() {
	case tracepb.Status_STATUS_CODE_OK:
		out.Status = span.StatusOK
	case tracepb.Status_STATUS_CODE_ERROR:
		out.Status = span.StatusError
	default:
		out.Status = span.StatusUnset
	}
	out.StatusMessage = clip(s.GetStatus().GetMessage(), maxShortLength)
	if name := scope.GetName(); name != "" && len(out.Attributes) < maxAttributes {
		out.Attributes["otel.scope.name"] = clip(name, maxValueLength)
		if v := scope.GetVersion(); v != "" {
			out.Attributes["otel.scope.version"] = clip(v, maxValueLength)
		}
	}
	out.Op = opOf(out.Kind, out.Attributes)
	// A span whose parent ran elsewhere, or that has none, starts its service's part of the
	// trace. For SDKs that do not say where the parent ran, an entry point is taken for one.
	flags := s.GetFlags()
	if flags&flagRemoteKnown != 0 {
		out.IsSegment = parent == "" || flags&flagRemote != 0
	} else {
		out.IsSegment = parent == "" || out.Kind == span.KindServer || out.Kind == span.KindConsumer
	}
	for _, e := range s.GetEvents()[:min(len(s.GetEvents()), maxEvents)] {
		out.Events = append(out.Events, span.Event{
			Name:       clip(e.GetName(), maxShortLength),
			Time:       eventTime(e.GetTimeUnixNano(), out),
			Attributes: nonEmpty(attributes(e.GetAttributes(), maxValueLength)),
		})
	}
	for _, l := range s.GetLinks()[:min(len(s.GetLinks()), maxLinks)] {
		t, okT := span.TraceID(hex.EncodeToString(l.GetTraceId()))
		id, okS := span.SpanID(hex.EncodeToString(l.GetSpanId()))
		if okT && okS {
			out.Links = append(out.Links, span.Link{TraceID: t, SpanID: id, Attributes: nonEmpty(attributes(l.GetAttributes(), maxValueLength))})
		}
	}
	return out, true
}

func eventTime(nanos uint64, s span.Span) time.Time {
	if t, ok := unixNano(nanos); ok {
		return t
	}
	return s.Start.Add(s.Duration)
}

// unixNano reads an OTLP timestamp; zero means unset.
func unixNano(nanos uint64) (time.Time, bool) {
	if nanos == 0 || nanos > math.MaxInt64 {
		return time.Time{}, false
	}
	return time.Unix(0, int64(nanos)).UTC(), true
}

func kindOf(k tracepb.Span_SpanKind) span.Kind {
	switch k {
	case tracepb.Span_SPAN_KIND_SERVER:
		return span.KindServer
	case tracepb.Span_SPAN_KIND_CLIENT:
		return span.KindClient
	case tracepb.Span_SPAN_KIND_PRODUCER:
		return span.KindProducer
	case tracepb.Span_SPAN_KIND_CONSUMER:
		return span.KindConsumer
	}
	return span.KindInternal
}

// opOf names what a span does from its semantic convention attributes, old names included.
func opOf(kind span.Kind, attrs map[string]any) string {
	has := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := attrs[k]; ok {
				return true
			}
		}
		return false
	}
	switch {
	case has("http.request.method", "http.method"):
		if kind == span.KindServer {
			return "http.server"
		}
		return "http.client"
	case has("db.system.name", "db.system"):
		return "db"
	case has("messaging.system"):
		if kind == span.KindConsumer {
			return "queue.process"
		}
		return "queue.publish"
	case has("rpc.system", "rpc.system.name"):
		if kind == span.KindServer {
			return "rpc.server"
		}
		return "rpc.client"
	}
	return ""
}

// attributes converts OTLP attributes to plain values, each string cut to limit.
func attributes(kvs []*commonpb.KeyValue, limit int) map[string]any {
	out := map[string]any{}
	for _, kv := range kvs {
		if len(out) >= maxAttributes {
			break
		}
		k := clip(kv.GetKey(), maxKeyLength)
		if k == "" {
			continue
		}
		if v, ok := value(kv.GetValue(), limit, 0); ok {
			out[k] = v
		}
	}
	return out
}

func value(v *commonpb.AnyValue, limit, depth int) (any, bool) {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return clip(x.StringValue, limit), true
	case *commonpb.AnyValue_BoolValue:
		return x.BoolValue, true
	case *commonpb.AnyValue_IntValue:
		return x.IntValue, true
	case *commonpb.AnyValue_DoubleValue:
		return x.DoubleValue, true
	case *commonpb.AnyValue_BytesValue:
		return clip(base64.StdEncoding.EncodeToString(x.BytesValue), limit), true
	case *commonpb.AnyValue_ArrayValue:
		if depth >= maxMapDepth {
			return nil, false
		}
		values := x.ArrayValue.GetValues()
		list := make([]any, 0, min(len(values), maxArrayValues))
		for _, item := range values[:min(len(values), maxArrayValues)] {
			if iv, ok := value(item, limit, depth+1); ok {
				list = append(list, iv)
			}
		}
		return list, true
	case *commonpb.AnyValue_KvlistValue:
		if depth >= maxMapDepth {
			return nil, false
		}
		m := map[string]any{}
		for _, kv := range x.KvlistValue.GetValues() {
			if len(m) >= maxAttributes {
				break
			}
			if iv, ok := value(kv.GetValue(), limit, depth+1); ok && kv.GetKey() != "" {
				m[clip(kv.GetKey(), maxKeyLength)] = iv
			}
		}
		return m, true
	}
	return nil, false
}

func stringAttr(attrs map[string]any, k string) string {
	s, _ := attrs[k].(string)
	return strings.TrimSpace(s)
}

// clip cuts s to at most limit bytes on a character boundary, dropping invalid UTF-8 and NUL,
// which Postgres text cannot hold.
func clip(s string, limit int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func nonEmpty(m map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	return m
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
