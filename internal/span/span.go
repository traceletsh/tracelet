// Package span is Tracelet's model of a span of a trace. It follows OpenTelemetry's span, so
// spans from Sentry SDKs and from OTLP are stored and shown alike.
package span

import (
	"encoding/hex"
	"strings"
	"time"
)

// Kind is how a span relates to the services around it, as in OpenTelemetry.
type Kind string

const (
	KindInternal Kind = "internal"
	KindServer   Kind = "server"
	KindClient   Kind = "client"
	KindProducer Kind = "producer"
	KindConsumer Kind = "consumer"
)

func (k Kind) Valid() bool {
	switch k {
	case KindInternal, KindServer, KindClient, KindProducer, KindConsumer:
		return true
	}
	return false
}

// Status is a span's outcome, as in OpenTelemetry: unset unless the instrumentation said.
type Status string

const (
	StatusUnset Status = "unset"
	StatusOK    Status = "ok"
	StatusError Status = "error"
)

// Source names the protocol a span arrived in.
type Source string

const (
	SourceSentry Source = "sentry"
	SourceOTLP   Source = "otlp"
)

type Span struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
	// SegmentID is the span ID of the segment this span belongs to: the root of one service's
	// part of the trace, such as a Sentry transaction. A segment's is its own.
	SegmentID string
	IsSegment bool
	Name      string
	Kind      Kind
	// Op groups spans by what they do, such as http.server or db, in Sentry's terms. OTLP spans
	// get one derived from their attributes.
	Op            string
	Status        Status
	StatusMessage string
	Start         time.Time
	Duration      time.Duration
	Service       string
	Release       string
	Environment   string
	Attributes    map[string]any
	Events        []Event
	Links         []Link
	// Resource describes what produced the span: the SDK, host, OS, browser or runtime. Only
	// segments keep it; the spans under one share it.
	Resource map[string]any
	Source   Source
}

// Event is something that happened during a span, such as an exception.
type Event struct {
	Name       string         `json:"name"`
	Time       time.Time      `json:"time"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// Link points at a span of another trace or another part of this one, such as the request
// that queued a job.
type Link struct {
	TraceID    string         `json:"trace_id"`
	SpanID     string         `json:"span_id"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// KindForOp guesses a span's kind from its Sentry op, for SDKs that do not send one.
func KindForOp(op string) Kind {
	switch {
	case op == "http.server", strings.HasPrefix(op, "rpc.server"), strings.HasPrefix(op, "grpc.server"):
		return KindServer
	case op == "http.client", strings.HasPrefix(op, "db"), strings.HasPrefix(op, "cache"),
		strings.HasPrefix(op, "rpc.client"), strings.HasPrefix(op, "grpc.client"):
		return KindClient
	case strings.HasPrefix(op, "queue.publish"), strings.HasPrefix(op, "queue.submit"):
		return KindProducer
	case strings.HasPrefix(op, "queue.process"), strings.HasPrefix(op, "queue.task"):
		return KindConsumer
	}
	return KindInternal
}

// TraceID returns id in the form spans are stored in, if it is a valid trace ID: 32 hex digits,
// with or without UUID dashes, not all zero.
func TraceID(id string) (string, bool) {
	return hexID(strings.ReplaceAll(id, "-", ""), 32)
}

// SpanID returns id in the form spans are stored in, if it is a valid span ID: 16 hex digits,
// not all zero.
func SpanID(id string) (string, bool) {
	return hexID(id, 16)
}

func hexID(id string, size int) (string, bool) {
	id = strings.ToLower(id)
	if len(id) != size || strings.Trim(id, "0") == "" {
		return "", false
	}
	if _, err := hex.DecodeString(id); err != nil {
		return "", false
	}
	return id, true
}
