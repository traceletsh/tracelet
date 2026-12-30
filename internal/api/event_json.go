package api

import (
	"time"

	"github.com/traceletsh/tracelet/internal/event"
)

// eventJSON is an event as the API shows it. It is mapped from the stored event field by field,
// so the stored format can change without changing the API.
type eventJSON struct {
	EventID     string            `json:"event_id"`
	Timestamp   time.Time         `json:"timestamp"`
	Received    time.Time         `json:"received"`
	Platform    string            `json:"platform"`
	Level       event.Level       `json:"level"`
	Logger      string            `json:"logger,omitempty"`
	Message     string            `json:"message,omitempty"`
	Exceptions  []exceptionJSON   `json:"exceptions,omitempty"`
	RootCause   bool              `json:"root_cause,omitempty"`
	Stacktrace  *stacktraceJSON   `json:"stacktrace,omitempty"`
	Release     string            `json:"release,omitempty"`
	Environment string            `json:"environment,omitempty"`
	ServerName  string            `json:"server_name,omitempty"`
	Transaction string            `json:"transaction,omitempty"`
	User        *eventUserJSON    `json:"user,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
	Contexts    map[string]any    `json:"contexts,omitempty"`
	Request     *requestJSON      `json:"request,omitempty"`
	Breadcrumbs []breadcrumbJSON  `json:"breadcrumbs,omitempty"`
	TraceID     string            `json:"trace_id,omitempty"`
	SpanID      string            `json:"span_id,omitempty"`
	SDK         *sdkJSON          `json:"sdk,omitempty"`
	Extra       map[string]any    `json:"extra,omitempty"`
}

type exceptionJSON struct {
	Type       string          `json:"type,omitempty"`
	Value      string          `json:"value,omitempty"`
	Module     string          `json:"module,omitempty"`
	Mechanism  *mechanismJSON  `json:"mechanism,omitempty"`
	Stacktrace *stacktraceJSON `json:"stacktrace,omitempty"`
}

type mechanismJSON struct {
	Type      string `json:"type,omitempty"`
	Handled   *bool  `json:"handled,omitempty"`
	Synthetic bool   `json:"synthetic,omitempty"`
}

type stacktraceJSON struct {
	Frames    []frameJSON `json:"frames"`
	RawFrames []frameJSON `json:"raw_frames,omitempty"`
}

type frameJSON struct {
	Filename    string              `json:"filename,omitempty"`
	AbsPath     string              `json:"abs_path,omitempty"`
	Module      string              `json:"module,omitempty"`
	Function    string              `json:"function,omitempty"`
	Package     string              `json:"package,omitempty"`
	Lineno      int                 `json:"lineno,omitempty"`
	Colno       int                 `json:"colno,omitempty"`
	InApp       *bool               `json:"in_app,omitempty"`
	ContextLine string              `json:"context_line,omitempty"`
	PreContext  []string            `json:"pre_context,omitempty"`
	PostContext []string            `json:"post_context,omitempty"`
	Vars        map[string]any      `json:"vars,omitempty"`
	SourceMap   *frameSourceMapJSON `json:"source_map,omitempty"`
}

type frameSourceMapJSON struct {
	Status event.SourceMapStatus `json:"status"`
	URL    string                `json:"url,omitempty"`
}

type eventUserJSON struct {
	ID        string         `json:"id,omitempty"`
	Email     string         `json:"email,omitempty"`
	Username  string         `json:"username,omitempty"`
	Name      string         `json:"name,omitempty"`
	IPAddress string         `json:"ip_address,omitempty"`
	Segment   string         `json:"segment,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
}

type requestJSON struct {
	URL         string            `json:"url,omitempty"`
	Method      string            `json:"method,omitempty"`
	QueryString string            `json:"query_string,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Cookies     string            `json:"cookies,omitempty"`
	Data        any               `json:"data,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
}

type breadcrumbJSON struct {
	Timestamp time.Time      `json:"timestamp"`
	Type      string         `json:"type,omitempty"`
	Category  string         `json:"category,omitempty"`
	Message   string         `json:"message,omitempty"`
	Level     event.Level    `json:"level,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
}

type sdkJSON struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

func toEvent(e *event.Event) eventJSON {
	out := eventJSON{
		EventID: e.EventID, Timestamp: e.Timestamp, Received: e.Received, Platform: e.Platform, Level: e.Level,
		Logger: e.Logger, Message: e.Message, RootCause: e.RootCause, Stacktrace: toStacktrace(e.Stacktrace),
		Release: e.Release, Environment: e.Environment, ServerName: e.ServerName, Transaction: e.Transaction,
		Tags: e.Tags, Contexts: e.Contexts, TraceID: e.TraceID, SpanID: e.SpanID,
		Extra: e.Extra,
	}
	for _, x := range e.Exceptions {
		ex := exceptionJSON{Type: x.Type, Value: x.Value, Module: x.Module, Stacktrace: toStacktrace(x.Stacktrace)}
		if m := x.Mechanism; m != nil {
			ex.Mechanism = &mechanismJSON{Type: m.Type, Handled: m.Handled, Synthetic: m.Synthetic}
		}
		out.Exceptions = append(out.Exceptions, ex)
	}
	if u := e.User; u != nil {
		out.User = &eventUserJSON{ID: u.ID, Email: u.Email, Username: u.Username, Name: u.Name,
			IPAddress: u.IPAddress, Segment: u.Segment, Data: u.Data}
	}
	if r := e.Request; r != nil {
		out.Request = &requestJSON{URL: r.URL, Method: r.Method, QueryString: r.QueryString, Headers: r.Headers,
			Cookies: r.Cookies, Data: r.Data, Env: r.Env}
	}
	for _, b := range e.Breadcrumbs {
		out.Breadcrumbs = append(out.Breadcrumbs, breadcrumbJSON{Timestamp: b.Timestamp, Type: b.Type,
			Category: b.Category, Message: b.Message, Level: b.Level, Data: b.Data})
	}
	if s := e.SDK; s != nil {
		out.SDK = &sdkJSON{Name: s.Name, Version: s.Version}
	}
	return out
}

func toStacktrace(s *event.Stacktrace) *stacktraceJSON {
	if s == nil {
		return nil
	}
	return &stacktraceJSON{Frames: toFrames(s.Frames), RawFrames: toFrames(s.RawFrames)}
}

func toFrames(frames []event.Frame) []frameJSON {
	if frames == nil {
		return nil
	}
	out := make([]frameJSON, len(frames))
	for i, f := range frames {
		out[i] = frameJSON{Filename: f.Filename, AbsPath: f.AbsPath, Module: f.Module, Function: f.Function,
			Package: f.Package, Lineno: f.Lineno, Colno: f.Colno, InApp: f.InApp, ContextLine: f.ContextLine,
			PreContext: f.PreContext, PostContext: f.PostContext, Vars: f.Vars}
		if sm := f.SourceMap; sm != nil {
			out[i].SourceMap = &frameSourceMapJSON{Status: sm.Status, URL: sm.URL}
		}
	}
	return out
}
