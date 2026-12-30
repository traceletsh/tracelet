package sentry

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"

	"github.com/traceletsh/tracelet/internal/span"
)

const (
	maxSpanNameLength  = 2048
	maxAttributeLength = 4096
	maxAttributes      = 256
	maxArrayValues     = 64
	maxLinks           = 128
)

// Attributes the span columns hold, so they are not kept twice.
var promotedAttributes = []string{
	"sentry.op", "sentry.kind", "sentry.release", "sentry.environment", "sentry.segment.id",
	"sentry.status.message", "sentry.trace_lifecycle",
}

// resourceAttribute tells attributes that describe what sent a span, rather than the span: they
// are the same for every span of a segment, so the segment keeps them and its spans do not.
func resourceAttribute(key string) bool {
	switch key {
	case "sentry.platform", "user_agent.original", "sentry.sdk.integrations":
		return true
	}
	for _, prefix := range []string{"sentry.sdk.", "os.", "device.", "process.", "host.", "culture.", "app."} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return strings.HasPrefix(key, "browser.") && !strings.HasPrefix(key, "browser.web_vital.")
}

// Web Vitals as transactions name their measurements, and as streamed spans name them.
var webVitals = map[string]bool{"lcp": true, "fcp": true, "cls": true, "ttfb": true, "fp": true, "inp": true, "fid": true}

// spanItems reads a span item: the batch of streamed spans current SDKs send, or the single
// standalone span older JavaScript SDKs send for Web Vitals. Spans it cannot read are dropped.
func spanItems(payload []byte, maxSpans int) []span.Span {
	var batch struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(payload, &batch); err != nil {
		return nil
	}
	if batch.Items == nil {
		if s, ok := legacySpan(payload); ok {
			return []span.Span{s}
		}
		return nil
	}
	var out []span.Span
	for _, raw := range batch.Items {
		if len(out) == maxSpans {
			break
		}
		if s, ok := streamedSpan(raw); ok {
			out = append(out, s)
		}
	}
	return out
}

type rawStreamedSpan struct {
	TraceID        string                     `json:"trace_id"`
	SpanID         string                     `json:"span_id"`
	ParentSpanID   string                     `json:"parent_span_id"`
	Name           string                     `json:"name"`
	Status         string                     `json:"status"`
	IsSegment      bool                       `json:"is_segment"`
	StartTimestamp json.RawMessage            `json:"start_timestamp"`
	EndTimestamp   json.RawMessage            `json:"end_timestamp"`
	Attributes     map[string]json.RawMessage `json:"attributes"`
	Links          []rawLink                  `json:"links"`
}

type rawLink struct {
	TraceID    string                     `json:"trace_id"`
	SpanID     string                     `json:"span_id"`
	Attributes map[string]json.RawMessage `json:"attributes"`
}

func streamedSpan(raw json.RawMessage) (span.Span, bool) {
	var r rawStreamedSpan
	if json.Unmarshal(raw, &r) != nil {
		return span.Span{}, false
	}
	attrs := typedAttributes(r.Attributes)
	s := span.Span{
		ParentSpanID:  validSpanID(r.ParentSpanID),
		IsSegment:     r.IsSegment,
		Name:          truncate(strings.TrimSpace(r.Name), maxSpanNameLength),
		Op:            stringAttribute(attrs, "sentry.op"),
		Kind:          span.Kind(stringAttribute(attrs, "sentry.kind")),
		Status:        streamedStatus(r.Status),
		StatusMessage: stringAttribute(attrs, "sentry.status.message"),
		Release:       truncate(stringAttribute(attrs, "sentry.release"), maxShortLength),
		Environment:   truncate(stringAttribute(attrs, "sentry.environment"), maxShortLength),
		SegmentID:     validSpanID(stringAttribute(attrs, "sentry.segment.id")),
		Source:        span.SourceSentry,
	}
	var ok bool
	if s.TraceID, ok = span.TraceID(r.TraceID); !ok {
		return span.Span{}, false
	}
	if s.SpanID, ok = span.SpanID(r.SpanID); !ok {
		return span.Span{}, false
	}
	if !times(&s, r.StartTimestamp, r.EndTimestamp) {
		return span.Span{}, false
	}
	for _, l := range r.Links {
		if len(s.Links) == maxLinks {
			break
		}
		if link, ok := spanLink(l.TraceID, l.SpanID, typedAttributes(l.Attributes)); ok {
			s.Links = append(s.Links, link)
		}
	}
	finish(&s, attrs)
	return s, true
}

type rawLegacySpan struct {
	TraceID        string          `json:"trace_id"`
	SpanID         string          `json:"span_id"`
	ParentSpanID   string          `json:"parent_span_id"`
	SegmentID      string          `json:"segment_id"`
	IsSegment      bool            `json:"is_segment"`
	Op             string          `json:"op"`
	Description    string          `json:"description"`
	Status         string          `json:"status"`
	Origin         string          `json:"origin"`
	StartTimestamp json.RawMessage `json:"start_timestamp"`
	Timestamp      json.RawMessage `json:"timestamp"`
	Data           map[string]any  `json:"data"`
	Tags           json.RawMessage `json:"tags"`
	Measurements   json.RawMessage `json:"measurements"`
}

// legacySpan reads a span in the format of a transaction's spans, alone or inside one.
func legacySpan(raw json.RawMessage) (span.Span, bool) {
	var r rawLegacySpan
	if json.Unmarshal(raw, &r) != nil {
		return span.Span{}, false
	}
	return r.convert("", span.Span{})
}

// convert turns a transaction's span into a span of segment, or a standalone span when segment
// is zero. traceID is the transaction's, for spans that leave theirs out.
func (r rawLegacySpan) convert(traceID string, segment span.Span) (span.Span, bool) {
	s := span.Span{
		ParentSpanID: validSpanID(r.ParentSpanID),
		SegmentID:    validSpanID(r.SegmentID),
		IsSegment:    r.IsSegment,
		Op:           truncate(strings.TrimSpace(r.Op), maxShortLength),
		Name:         truncate(strings.TrimSpace(r.Description), maxSpanNameLength),
		Release:      segment.Release,
		Environment:  segment.Environment,
		Source:       span.SourceSentry,
	}
	s.Status, s.StatusMessage = transactionStatus(r.Status)
	if segment.SpanID != "" {
		s.SegmentID, s.IsSegment = segment.SpanID, false
	}
	var ok bool
	if s.TraceID, ok = span.TraceID(r.TraceID); !ok {
		if s.TraceID = traceID; s.TraceID == "" {
			return span.Span{}, false
		}
	}
	if s.SpanID, ok = span.SpanID(r.SpanID); !ok {
		return span.Span{}, false
	}
	if !times(&s, r.StartTimestamp, r.Timestamp) {
		return span.Span{}, false
	}
	attrs := map[string]any{}
	for k, v := range r.Data {
		attrs[k] = v
	}
	for k, v := range tags(r.Tags) {
		attrs[k] = v
	}
	if r.Origin != "" {
		attrs["sentry.origin"] = r.Origin
	}
	addMeasurements(attrs, r.Measurements)
	finish(&s, attrs)
	return s, true
}

// transaction reads a transaction event: its root span from the trace context, then its spans,
// at most maxSpans in all. The root becomes the segment and keeps what describes the sender.
func transaction(payload []byte, maxSpans int) []span.Span {
	var r struct {
		Transaction     string                          `json:"transaction"`
		StartTimestamp  json.RawMessage                 `json:"start_timestamp"`
		Timestamp       json.RawMessage                 `json:"timestamp"`
		Release         flexString                      `json:"release"`
		Dist            flexString                      `json:"dist"`
		Environment     flexString                      `json:"environment"`
		ServerName      flexString                      `json:"server_name"`
		Platform        flexString                      `json:"platform"`
		Tags            json.RawMessage                 `json:"tags"`
		User            *rawUser                        `json:"user"`
		Request         *rawRequest                     `json:"request"`
		SDK             *struct{ Name, Version string } `json:"sdk"`
		Measurements    json.RawMessage                 `json:"measurements"`
		TransactionInfo struct {
			Source string `json:"source"`
		} `json:"transaction_info"`
		Contexts map[string]json.RawMessage `json:"contexts"`
		Spans    []rawLegacySpan            `json:"spans"`
	}
	if json.Unmarshal(payload, &r) != nil {
		return nil
	}
	var trace struct {
		TraceID      string         `json:"trace_id"`
		SpanID       string         `json:"span_id"`
		ParentSpanID string         `json:"parent_span_id"`
		Op           string         `json:"op"`
		Status       string         `json:"status"`
		Origin       string         `json:"origin"`
		Data         map[string]any `json:"data"`
	}
	if json.Unmarshal(r.Contexts["trace"], &trace) != nil {
		return nil
	}
	root := rawLegacySpan{
		TraceID: trace.TraceID, SpanID: trace.SpanID, ParentSpanID: trace.ParentSpanID, Op: trace.Op,
		Description: r.Transaction, Status: trace.Status, Origin: trace.Origin, IsSegment: true,
		StartTimestamp: r.StartTimestamp, Timestamp: r.Timestamp, Data: trace.Data, Tags: r.Tags,
		Measurements: r.Measurements,
	}
	seg, ok := root.convert("", span.Span{})
	if !ok {
		return nil
	}
	seg.SegmentID = seg.SpanID
	seg.Release = truncate(strings.TrimSpace(string(r.Release)), maxShortLength)
	seg.Environment = truncate(strings.TrimSpace(string(r.Environment)), maxShortLength)
	if r.TransactionInfo.Source != "" {
		seg.Attributes["sentry.segment.name.source"] = r.TransactionInfo.Source
	}
	if r.Dist != "" {
		seg.Attributes["sentry.dist"] = string(r.Dist)
	}
	if u := r.User; u != nil {
		if e := u.convert(); e != nil {
			setString(seg.Attributes, "user.id", e.ID)
			setString(seg.Attributes, "user.email", e.Email)
			setString(seg.Attributes, "user.name", e.Username)
			setString(seg.Attributes, "user.ip_address", e.IPAddress)
		}
	}
	if req := r.Request; req != nil {
		if e := req.convert(); e != nil {
			setDefault(seg.Attributes, "url.full", e.URL)
			setDefault(seg.Attributes, "http.request.method", e.Method)
		}
	}
	res := map[string]any{}
	setString(res, "host.name", string(r.ServerName))
	setString(res, "sentry.platform", string(r.Platform))
	if r.SDK != nil {
		setString(res, "sentry.sdk.name", r.SDK.Name)
		setString(res, "sentry.sdk.version", r.SDK.Version)
	}
	for name, prefix := range map[string]string{"os": "os.", "browser": "browser.", "runtime": "process.runtime.", "device": "device."} {
		var ctx map[string]any
		if json.Unmarshal(r.Contexts[name], &ctx) != nil {
			continue
		}
		for k, v := range ctx {
			if k != "type" {
				setValue(res, prefix+k, v)
			}
		}
	}
	maps.Copy(res, seg.Resource)
	seg.Resource = nonEmpty(res)

	out := []span.Span{seg}
	for _, raw := range r.Spans {
		if len(out) == maxSpans {
			seg.Attributes["tracelet.dropped_spans"] = len(r.Spans) + 1 - maxSpans
			break
		}
		if s, ok := raw.convert(seg.TraceID, seg); ok {
			out = append(out, s)
		}
	}
	return out
}

// times sets a span's start and duration; a span ending before it starts lasts no time.
func times(s *span.Span, start, end json.RawMessage) bool {
	from, ok := parseTimestamp(start)
	if !ok {
		return false
	}
	s.Start = from
	if to, ok := parseTimestamp(end); ok && to.After(from) {
		s.Duration = to.Sub(from)
	}
	return true
}

// finish fills in what follows from the rest: name, kind and segment, and splits the
// attributes into the span's own and its resource.
func finish(s *span.Span, attrs map[string]any) {
	if s.Name == "" {
		s.Name = s.Op
	}
	if s.Name == "" {
		s.Name = "span"
	}
	if !s.Kind.Valid() {
		s.Kind = kindForOp(s.Op)
	}
	if s.IsSegment {
		s.SegmentID = s.SpanID
	}
	for _, k := range promotedAttributes {
		delete(attrs, k)
	}
	s.Attributes = map[string]any{}
	res := map[string]any{}
	for k, v := range attrs {
		switch {
		case !resourceAttribute(k):
			if len(s.Attributes) < maxAttributes {
				s.Attributes[k] = v
			}
		case s.IsSegment:
			res[k] = v
		}
	}
	s.Resource = nonEmpty(res)
	s.StatusMessage = truncate(s.StatusMessage, maxShortLength)
}

// typedAttributes reads streamed attributes, each {"value": ..., "type": ...}, as plain values.
func typedAttributes(raw map[string]json.RawMessage) map[string]any {
	out := map[string]any{}
	for k, v := range raw {
		var typed struct {
			Value json.RawMessage `json:"value"`
		}
		if len(k) > maxTagKeyLength || json.Unmarshal(v, &typed) != nil || len(typed.Value) == 0 {
			continue
		}
		var value any
		d := json.NewDecoder(bytes.NewReader(typed.Value))
		d.UseNumber()
		if d.Decode(&value) != nil {
			continue
		}
		setValue(out, k, value)
	}
	return out
}

// setValue keeps strings, numbers, booleans and lists of them, cut to size.
func setValue(m map[string]any, k string, v any) {
	switch v := v.(type) {
	case string:
		setString(m, k, v)
	case json.Number, float64, bool:
		m[k] = v
	case []any:
		list := make([]any, 0, min(len(v), maxArrayValues))
		for _, item := range v[:min(len(v), maxArrayValues)] {
			switch item := item.(type) {
			case string:
				list = append(list, truncate(item, maxAttributeLength))
			case json.Number, float64, bool:
				list = append(list, item)
			}
		}
		if len(list) > 0 {
			m[k] = list
		}
	}
}

func setString(m map[string]any, k, v string) {
	if v = strings.TrimSpace(v); v != "" {
		m[k] = truncate(v, maxAttributeLength)
	}
}

func setDefault(m map[string]any, k, v string) {
	if _, ok := m[k]; !ok {
		setString(m, k, v)
	}
}

func stringAttribute(attrs map[string]any, k string) string {
	s, _ := attrs[k].(string)
	return strings.TrimSpace(s)
}

// addMeasurements keeps a transaction's measurements as attributes, Web Vitals under the names
// streamed spans give them.
func addMeasurements(attrs map[string]any, raw json.RawMessage) {
	var ms map[string]struct {
		Value json.Number `json:"value"`
	}
	if json.Unmarshal(raw, &ms) != nil {
		return
	}
	for name, m := range ms {
		if m.Value == "" {
			continue
		}
		if webVitals[name] {
			attrs["browser.web_vital."+name+".value"] = m.Value
		} else {
			attrs["sentry.measurement."+name] = m.Value
		}
	}
}

func spanLink(traceID, spanID string, attrs map[string]any) (span.Link, bool) {
	t, ok := span.TraceID(traceID)
	if !ok {
		return span.Link{}, false
	}
	s, ok := span.SpanID(spanID)
	if !ok {
		return span.Link{}, false
	}
	return span.Link{TraceID: t, SpanID: s, Attributes: nonEmpty(attrs)}, true
}

func validSpanID(id string) string {
	s, _ := span.SpanID(id)
	return s
}

func streamedStatus(s string) span.Status {
	switch s {
	case "ok":
		return span.StatusOK
	case "error":
		return span.StatusError
	}
	return span.StatusUnset
}

// transactionStatus maps a transaction's status, which names what went wrong, to OpenTelemetry's
// outcome plus that name.
func transactionStatus(s string) (span.Status, string) {
	switch s = strings.TrimSpace(s); s {
	case "":
		return span.StatusUnset, ""
	case "ok":
		return span.StatusOK, ""
	}
	return span.StatusError, s
}

func nonEmpty(m map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	return m
}

// kindForOp guesses a span's kind from its Sentry op, for SDKs that do not send one.
func kindForOp(op string) span.Kind {
	switch {
	case op == "http.server", strings.HasPrefix(op, "rpc.server"), strings.HasPrefix(op, "grpc.server"):
		return span.KindServer
	case op == "http.client", strings.HasPrefix(op, "db"), strings.HasPrefix(op, "cache"),
		strings.HasPrefix(op, "rpc.client"), strings.HasPrefix(op, "grpc.client"):
		return span.KindClient
	case strings.HasPrefix(op, "queue.publish"), strings.HasPrefix(op, "queue.submit"):
		return span.KindProducer
	case strings.HasPrefix(op, "queue.process"), strings.HasPrefix(op, "queue.task"):
		return span.KindConsumer
	}
	return span.KindInternal
}
