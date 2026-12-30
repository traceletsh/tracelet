package otlp

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/span"
	"github.com/traceletsh/tracelet/internal/stacktrace"
)

// maxStackLength bounds the stack trace text read from one exception.
const maxStackLength = 64 << 10

// export is what one export request carried.
type export struct {
	spans     []span.Span
	resources []*resource
	// failures are the exceptions spans recorded, in the order they came.
	failures []*failure
	// rejected counts spans that were invalid or over the limit.
	rejected int64
}

// failure is an exception a span recorded, read into its chain of exceptions.
type failure struct {
	span int
	// event is the exception's place among its span's events.
	event int
	time  time.Time
	chain []event.Exception
	// stack is the text when no parser could read it, kept so the event still shows it.
	stack  string
	extra  map[string]any
	merged bool
}

func readExport(resourceSpans []*tracepb.ResourceSpans, maxSpans int) *export {
	x := &export{}
	for _, rs := range resourceSpans {
		res := readResource(rs.GetResource().GetAttributes())
		for _, ss := range rs.GetScopeSpans() {
			for _, s := range ss.GetSpans() {
				if len(x.spans) >= maxSpans {
					x.rejected++
					continue
				}
				sp, ok := readSpan(s, ss.GetScope(), res)
				if !ok {
					x.rejected++
					continue
				}
				i := len(x.spans)
				x.spans = append(x.spans, sp)
				x.resources = append(x.resources, res)
				recorded := 0
				for j, e := range s.GetEvents() {
					if e.GetName() == "exception" && recorded < maxSpanFailures && len(x.failures) < maxFailures {
						recorded++
						f := readFailure(i, e, sp, res)
						f.event = j
						x.failures = append(x.failures, f)
					}
				}
			}
		}
	}
	index := x.index()
	for i := range x.spans {
		sp := &x.spans[i]
		if sp.IsSegment {
			sp.SegmentID = sp.SpanID
			sp.Resource = nonEmpty(x.resources[i].attributes)
		}
	}
	// Spans whose segment is in the export get it now; the store fills in the others once
	// their parents arrive.
	for i := range x.spans {
		if seg := x.segment(i, index); seg.IsSegment {
			x.spans[i].SegmentID = seg.SpanID
		}
	}
	return x
}

// segment is the span's segment, or the outermost of its ancestors in the export.
func (x *export) segment(i int, index map[string]int) span.Span {
	s := x.spans[i]
	for hops := 0; !s.IsSegment && hops < len(x.spans); hops++ {
		p, ok := index[key(s.TraceID, s.ParentSpanID)]
		if !ok {
			break
		}
		s = x.spans[p]
	}
	return s
}

func key(traceID, spanID string) string { return traceID + "/" + spanID }

func (x *export) index() map[string]int {
	out := make(map[string]int, len(x.spans))
	for i, sp := range x.spans {
		out[key(sp.TraceID, sp.SpanID)] = i
	}
	return out
}

// Go's error types that only say how an error was made, not what went wrong.
var genericGoTypes = map[string]bool{
	"*errors.errorString": true, "*fmt.wrapError": true, "*fmt.wrapErrors": true, "*errors.joinError": true,
}

func readFailure(i int, e *tracepb.Span_Event, sp span.Span, res *resource) *failure {
	attrs := attributes(e.GetAttributes(), maxStackLength)
	typ := clip(stringAttr(attrs, "exception.type"), maxShortLength)
	message := clip(stringAttr(attrs, "exception.message"), maxValueLength)
	text := stringAttr(attrs, "exception.stacktrace")
	f := &failure{span: i, time: eventTime(e.GetTimeUnixNano(), sp), extra: map[string]any{}}
	for k, v := range attrs {
		if !strings.HasPrefix(k, "exception.") {
			f.extra[k] = v
		}
	}
	lang := stacktrace.LanguageOf(res.language)
	if lang == stacktrace.Go && genericGoTypes[typ] {
		f.extra["exception.type"] = typ
		typ = ""
	}
	f.chain = stacktrace.Parse(lang, text)
	if len(f.chain) == 0 {
		f.chain = []event.Exception{{Type: typ, Value: message}}
		f.stack = clip(text, maxStackLength)
		return f
	}
	raised := &f.chain[len(f.chain)-1]
	if raised.Type == "" {
		raised.Type = typ
	}
	if raised.Value == "" {
		raised.Value = message
	}
	return f
}

func (f *failure) raised() event.Exception { return f.chain[len(f.chain)-1] }

// Bounds on the exceptions read of one export, so a crafted export cannot make merging them
// slow: only so many per span and in all, ancestors this far up, and chains this long.
const (
	maxSpanFailures = 16
	maxFailures     = 1000
	maxMergeHops    = 64
	maxChain        = 32
)

// minQuotedLength is how long a message must be to recognize it inside a wrapping error's.
const minQuotedLength = 8

// includes tells whether this failure already carries x: as one of its chain, or quoted in its
// message, as Go's %w wrapping does.
func (f *failure) includes(x event.Exception) bool {
	for _, c := range f.chain {
		if c.Type == x.Type && c.Value == x.Value {
			return true
		}
	}
	v := strings.TrimSpace(x.Value)
	return len(v) >= minQuotedLength && strings.Contains(f.raised().Value, v)
}

// mergeFailures makes one failure of an exception that several spans recorded as it passed
// through them, or that an outer span recorded wrapped. The outermost recording keeps the
// chain, with the first cause leading, so the error is reported once and by its root cause.
// Only spans in the same export can be matched.
func (x *export) mergeFailures() {
	index := x.index()
	bySpan := map[int][]*failure{}
	for _, f := range x.failures {
		bySpan[f.span] = append(bySpan[f.span], f)
	}
	parent := func(i int) (int, bool) {
		sp := x.spans[i]
		if sp.ParentSpanID == "" {
			return 0, false
		}
		p, ok := index[key(sp.TraceID, sp.ParentSpanID)]
		return p, ok && p != i
	}
	// Inner recordings first, so a chain gathered on one span moves on to the next one out.
	depth := map[int]int{}
	for i := range bySpan {
		d, j := 0, i
		for p, ok := parent(j); ok && d < maxMergeHops; p, ok = parent(j) {
			d, j = d+1, p
		}
		depth[i] = d
	}
	order := slices.Clone(x.failures)
	slices.SortStableFunc(order, func(a, b *failure) int { return depth[b.span] - depth[a.span] })
	for _, f := range order {
		a := f.span
		for hops := 0; hops < maxMergeHops; hops++ {
			p, ok := parent(a)
			if !ok {
				break
			}
			a = p
			outer := firstIncluding(bySpan[a], f.raised())
			if outer == nil {
				continue
			}
			if !outerHasChain(outer, f) && len(outer.chain)+len(f.chain) <= maxChain {
				outer.chain = append(append([]event.Exception{}, f.chain...), outer.chain...)
			}
			f.merged = true
			break
		}
	}
}

func firstIncluding(fs []*failure, x event.Exception) *failure {
	for _, f := range fs {
		if !f.merged && f.includes(x) {
			return f
		}
	}
	return nil
}

// outerHasChain tells whether outer's chain already holds the inner exception itself, rather
// than only quoting its message.
func outerHasChain(outer, inner *failure) bool {
	r := inner.raised()
	for _, c := range outer.chain {
		if c.Type == r.Type && c.Value == r.Value {
			return true
		}
	}
	return false
}

// platforms maps telemetry.sdk.language to the platform events name.
var platforms = map[string]string{
	"python": event.PlatformPython, "nodejs": event.PlatformNode, "webjs": event.PlatformJavaScript,
	"go": event.PlatformGo, "java": "java", "dotnet": "csharp", "ruby": "ruby", "php": "php", "rust": "rust", "swift": "cocoa", "erlang": "elixir",
	"cpp": "native",
}

// errorEvents turns the failures left after merging into error events, linked to their span.
func (x *export) errorEvents() []*event.Event {
	index := x.index()
	var out []*event.Event
	for _, f := range x.failures {
		if f.merged {
			continue
		}
		sp := x.spans[f.span]
		res := x.resources[f.span]
		segment := x.segment(f.span, index)
		e := &event.Event{
			EventID:     eventID(sp, f),
			Timestamp:   f.time,
			Source:      event.SourceOTLP,
			Platform:    firstNonEmpty(platforms[strings.ToLower(res.language)], event.PlatformOther),
			Level:       event.LevelError,
			Exceptions:  f.chain,
			RootCause:   true,
			Release:     res.release,
			Environment: res.environment,
			ServerName:  clip(stringAttr(res.attributes, "host.name"), maxShortLength),
			Transaction: segment.Name,
			TraceID:     sp.TraceID,
			SpanID:      sp.SpanID,
			Request:     requestOf(segment.Attributes),
			Contexts:    contexts(res.attributes),
			Extra:       f.extra,
		}
		if res.service != "" {
			e.Tags = map[string]string{"service": res.service}
		}
		if name := stringAttr(res.attributes, "telemetry.sdk.name"); name != "" {
			e.SDK = &event.SDK{Name: name + "." + strings.ToLower(res.language), Version: stringAttr(res.attributes, "telemetry.sdk.version")}
		}
		if f.stack != "" {
			e.Extra["exception.stacktrace"] = f.stack
		}
		if len(e.Extra) == 0 {
			e.Extra = nil
		}
		out = append(out, e)
	}
	return out
}

// eventID is the same each time an exporter sends the same exception again, however it splits
// or joins exports on retry, so a retried export does not report it twice.
func eventID(sp span.Span, f *failure) string {
	h := sha256.Sum256([]byte(sp.TraceID + sp.SpanID + strconv.FormatInt(f.time.UnixNano(), 10) + "/" + strconv.Itoa(f.event)))
	return hex.EncodeToString(h[:16])
}

func requestOf(attrs map[string]any) *event.Request {
	method := firstNonEmpty(stringAttr(attrs, "http.request.method"), stringAttr(attrs, "http.method"))
	url := firstNonEmpty(stringAttr(attrs, "url.full"), stringAttr(attrs, "http.url"))
	if url == "" {
		path := firstNonEmpty(stringAttr(attrs, "url.path"), stringAttr(attrs, "http.target"))
		host := firstNonEmpty(stringAttr(attrs, "server.address"), stringAttr(attrs, "http.host"))
		if path != "" && host != "" {
			url = firstNonEmpty(stringAttr(attrs, "url.scheme"), stringAttr(attrs, "http.scheme"), "http") + "://" + host + path
		} else {
			url = path
		}
		if q := stringAttr(attrs, "url.query"); q != "" && url != "" {
			url += "?" + q
		}
	}
	if method == "" && url == "" {
		return nil
	}
	return &event.Request{Method: method, URL: url}
}

func contexts(res map[string]any) map[string]any {
	out := map[string]any{}
	add := func(name string, fields map[string]string) {
		m := map[string]any{}
		for field, attr := range fields {
			if v := stringAttr(res, attr); v != "" {
				m[field] = v
			}
		}
		if len(m) > 0 {
			out[name] = m
		}
	}
	add("runtime", map[string]string{"name": "process.runtime.name", "version": "process.runtime.version"})
	add("os", map[string]string{"name": "os.type", "version": "os.version"})
	if len(out) == 0 {
		return nil
	}
	return out
}
