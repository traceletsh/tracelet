package sentry

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/span"
)

// Limits on what one event keeps, so a misbehaving SDK cannot make events huge or slow to group.
const (
	maxMessageLength    = 8192
	maxShortLength      = 256
	maxTagKeyLength     = 200
	maxTagValueLength   = 200
	maxTags             = 100
	maxExceptions       = 25
	maxFrames           = 250
	maxBreadcrumbs      = 100
	maxFingerprintParts = 50
	maxDebugImages      = 100
	// Paths and URLs of frames and debug images share a limit, so that one still matches the other.
	maxPathLength = 1024
)

var errNotObject = errors.New("event is not a JSON object")

// Normalize converts a Sentry event payload, from an envelope item or the legacy store endpoint,
// into an event.Event. It accepts every shape SDKs have sent over the years, and drops fields
// it cannot read instead of rejecting the event.
func Normalize(payload []byte, projectID int64, received time.Time) (*event.Event, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil || fields == nil {
		return nil, errNotObject
	}
	get := func(name string, v any) bool {
		raw, ok := fields[name]
		return ok && json.Unmarshal(raw, v) == nil
	}
	getString := func(name string, limit int) string {
		var s flexString
		get(name, &s)
		return truncate(strings.TrimSpace(string(s)), limit)
	}

	e := &event.Event{
		ProjectID:   projectID,
		Received:    received.UTC(),
		Source:      event.SourceSentry,
		Platform:    getString("platform", 64),
		Level:       parseLevel(getString("level", 32)),
		Logger:      getString("logger", maxShortLength),
		Release:     getString("release", maxShortLength),
		Dist:        getString("dist", 64),
		Environment: getString("environment", 64),
		ServerName:  getString("server_name", maxShortLength),
		Transaction: getString("transaction", maxShortLength),
	}
	e.EventID, _ = normalizeEventID(getString("event_id", 64))
	if e.Platform == "" {
		e.Platform = event.PlatformOther
	}
	e.Timestamp = received.UTC()
	if raw, ok := fields["timestamp"]; ok {
		if t, ok := parseTimestamp(raw); ok {
			e.Timestamp = t
		}
	}

	e.Message, e.MessageTemplate = message(fields["message"], fields["logentry"])
	e.Exceptions = exceptions(fields["exception"])
	if len(e.Exceptions) == 0 {
		// Very old SDKs sent a single exception object under its interface name.
		e.Exceptions = exceptions(fields["sentry.interfaces.Exception"])
	}
	var st rawStacktrace
	if get("stacktrace", &st) {
		e.Stacktrace = st.convert()
	}
	if e.Stacktrace == nil {
		e.Stacktrace = threadStacktrace(fields["threads"])
	}

	var user rawUser
	if get("user", &user) {
		e.User = user.convert()
	}
	e.Tags = tags(fields["tags"])
	var contexts map[string]any
	if get("contexts", &contexts) && len(contexts) > 0 {
		e.Contexts = contexts
		if trace, ok := contexts["trace"].(map[string]any); ok {
			traceID, _ := trace["trace_id"].(string)
			spanID, _ := trace["span_id"].(string)
			e.TraceID, _ = span.TraceID(traceID)
			e.SpanID, _ = span.SpanID(spanID)
		}
	}
	var req rawRequest
	if get("request", &req) {
		e.Request = req.convert()
	}
	e.Breadcrumbs = breadcrumbs(fields["breadcrumbs"], received)
	e.Fingerprint = fingerprint(fields["fingerprint"])
	var sdk rawSDK
	if get("sdk", &sdk) && (sdk.Name != "" || sdk.Version != "") {
		e.SDK = &event.SDK{Name: string(sdk.Name), Version: string(sdk.Version)}
	}
	var modules map[string]flexString
	if get("modules", &modules) && len(modules) > 0 {
		e.Modules = make(map[string]string, len(modules))
		for k, v := range modules {
			e.Modules[k] = string(v)
		}
	}
	var extra map[string]any
	if get("extra", &extra) && len(extra) > 0 {
		e.Extra = extra
	}
	e.DebugImages = debugImages(fields["debug_meta"])
	return e, nil
}

// debugImages keeps the images that source maps are looked up by; native ones, for
// symbolication, are dropped until Tracelet reads them.
func debugImages(raw json.RawMessage) []event.DebugImage {
	var meta struct {
		Images []json.RawMessage `json:"images"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &meta) != nil {
		return nil
	}
	var out []event.DebugImage
	for _, item := range meta.Images {
		var img struct {
			Type     flexString `json:"type"`
			CodeFile flexString `json:"code_file"`
			DebugID  flexString `json:"debug_id"`
		}
		if json.Unmarshal(item, &img) != nil || img.Type != "sourcemap" || img.CodeFile == "" || img.DebugID == "" {
			continue
		}
		out = append(out, event.DebugImage{
			Type: string(img.Type), CodeFile: truncate(string(img.CodeFile), maxPathLength), DebugID: truncate(string(img.DebugID), 64),
		})
		if len(out) == maxDebugImages {
			break
		}
	}
	return out
}

// flexString reads a JSON string, number or boolean as a string, and anything else as empty,
// because SDKs are not consistent about the types of ids and tag values.
type flexString string

func (s *flexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) == 0 || string(b) == "null":
		*s = ""
	case b[0] == '"':
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = flexString(v)
	case b[0] == '{' || b[0] == '[':
		*s = ""
	default:
		*s = flexString(b)
	}
	return nil
}

// flexInt reads a JSON number or numeric string; anything else is zero.
type flexInt int

func (n *flexInt) UnmarshalJSON(b []byte) error {
	var s flexString
	if err := s.UnmarshalJSON(b); err != nil {
		return err
	}
	f, err := strconv.ParseFloat(string(s), 64)
	if err == nil && f >= math.MinInt32 && f <= math.MaxInt32 {
		*n = flexInt(f)
	} else {
		*n = 0
	}
	return nil
}

// values unwraps the two ways SDKs send lists: a bare array, or an object with "values".
func values(raw json.RawMessage) []json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	var list []json.RawMessage
	if raw[0] == '[' {
		_ = json.Unmarshal(raw, &list)
		return list
	}
	var wrapped struct {
		Values []json.RawMessage `json:"values"`
	}
	if raw[0] == '{' && json.Unmarshal(raw, &wrapped) == nil {
		return wrapped.Values
	}
	return nil
}

func parseLevel(s string) event.Level {
	switch strings.ToLower(s) {
	case "fatal", "critical":
		return event.LevelFatal
	case "warning", "warn":
		return event.LevelWarning
	case "info", "log":
		return event.LevelInfo
	case "debug", "trace":
		return event.LevelDebug
	}
	return event.LevelError
}

// parseTimestamp reads seconds since the epoch (number or numeric string) or an RFC 3339 time,
// with or without a zone; times without a zone are UTC.
func parseTimestamp(raw json.RawMessage) (time.Time, bool) {
	var s flexString
	if json.Unmarshal(raw, &s) != nil || s == "" {
		return time.Time{}, false
	}
	if f, err := strconv.ParseFloat(string(s), 64); err == nil {
		if f <= 0 || f > 1e11 {
			return time.Time{}, false
		}
		sec, frac := math.Modf(f)
		return time.Unix(int64(sec), int64(math.Round(frac*1e6))*1e3).UTC(), true
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(layout, string(s)); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// message returns the formatted message and, when the SDK sent one, the template it was made
// from. "logentry" is the current field; "message" may be a string or the older object form.
func message(messageRaw, logentryRaw json.RawMessage) (formatted, template string) {
	type entry struct {
		Formatted flexString `json:"formatted"`
		Message   flexString `json:"message"`
	}
	var parts []entry
	for _, raw := range []json.RawMessage{logentryRaw, messageRaw} {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		var e entry
		if raw[0] == '{' {
			_ = json.Unmarshal(raw, &e)
		} else {
			var s flexString
			_ = json.Unmarshal(raw, &s)
			e.Formatted = s
		}
		parts = append(parts, e)
	}
	for _, p := range parts {
		if formatted == "" {
			formatted = string(p.Formatted)
		}
		if template == "" {
			template = string(p.Message)
		}
	}
	if formatted == "" {
		formatted = template
	}
	if template == formatted {
		template = ""
	}
	return truncate(formatted, maxMessageLength), truncate(template, maxMessageLength)
}

type rawMechanism struct {
	Type      flexString `json:"type"`
	Handled   *bool      `json:"handled"`
	Synthetic bool       `json:"synthetic"`
}

type rawException struct {
	Type       flexString     `json:"type"`
	Value      flexString     `json:"value"`
	Module     flexString     `json:"module"`
	Mechanism  *rawMechanism  `json:"mechanism"`
	Stacktrace *rawStacktrace `json:"stacktrace"`
}

func exceptions(raw json.RawMessage) []event.Exception {
	items := values(raw)
	if items == nil && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '{' {
		// A single exception object rather than a list.
		var probe struct {
			Type  json.RawMessage `json:"type"`
			Value json.RawMessage `json:"value"`
		}
		if json.Unmarshal(raw, &probe) == nil && (probe.Type != nil || probe.Value != nil) {
			items = []json.RawMessage{raw}
		}
	}
	// Keep the exceptions closest to the error when the chain is too long.
	if len(items) > maxExceptions {
		items = items[len(items)-maxExceptions:]
	}
	var out []event.Exception
	for _, item := range items {
		var x rawException
		if json.Unmarshal(item, &x) != nil {
			continue
		}
		e := event.Exception{
			Type:   truncate(string(x.Type), maxShortLength),
			Value:  truncate(string(x.Value), maxMessageLength),
			Module: truncate(string(x.Module), maxShortLength),
		}
		if x.Mechanism != nil {
			e.Mechanism = &event.Mechanism{Type: string(x.Mechanism.Type), Handled: x.Mechanism.Handled, Synthetic: x.Mechanism.Synthetic}
		}
		if x.Stacktrace != nil {
			e.Stacktrace = x.Stacktrace.convert()
		}
		if e.Type == "" && e.Value == "" && e.Stacktrace == nil {
			continue
		}
		out = append(out, e)
	}
	return out
}

// threadStacktrace picks the stack of the thread that crashed, else the current one, else the
// first one with frames.
func threadStacktrace(raw json.RawMessage) *event.Stacktrace {
	type thread struct {
		Crashed    bool           `json:"crashed"`
		Current    bool           `json:"current"`
		Stacktrace *rawStacktrace `json:"stacktrace"`
	}
	var threads []thread
	for _, item := range values(raw) {
		var t thread
		if json.Unmarshal(item, &t) == nil && t.Stacktrace != nil && len(t.Stacktrace.Frames) > 0 {
			threads = append(threads, t)
		}
	}
	if len(threads) == 0 {
		return nil
	}
	pick := threads[0]
	for _, want := range []func(thread) bool{
		func(t thread) bool { return t.Crashed },
		func(t thread) bool { return t.Current },
	} {
		if i := slices.IndexFunc(threads, want); i >= 0 {
			pick = threads[i]
			break
		}
	}
	return pick.Stacktrace.convert()
}

type rawFrame struct {
	Filename    flexString     `json:"filename"`
	AbsPath     flexString     `json:"abs_path"`
	Module      flexString     `json:"module"`
	Function    flexString     `json:"function"`
	Package     flexString     `json:"package"`
	Lineno      flexInt        `json:"lineno"`
	Colno       flexInt        `json:"colno"`
	InApp       *bool          `json:"in_app"`
	ContextLine flexString     `json:"context_line"`
	PreContext  []flexString   `json:"pre_context"`
	PostContext []flexString   `json:"post_context"`
	Vars        map[string]any `json:"vars"`
}

type rawStacktrace struct {
	Frames []json.RawMessage `json:"frames"`
}

func (s *rawStacktrace) convert() *event.Stacktrace {
	frames := s.Frames
	// Keep the frames nearest the error.
	if len(frames) > maxFrames {
		frames = frames[len(frames)-maxFrames:]
	}
	out := make([]event.Frame, 0, len(frames))
	for _, raw := range frames {
		var f rawFrame
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		out = append(out, event.Frame{
			Filename:    truncate(string(f.Filename), maxShortLength),
			AbsPath:     truncate(string(f.AbsPath), maxPathLength),
			Module:      truncate(string(f.Module), maxShortLength),
			Function:    truncate(string(f.Function), maxShortLength),
			Package:     truncate(string(f.Package), maxShortLength),
			Lineno:      int(f.Lineno),
			Colno:       int(f.Colno),
			InApp:       f.InApp,
			ContextLine: truncate(string(f.ContextLine), maxShortLength*4),
			PreContext:  lines(f.PreContext),
			PostContext: lines(f.PostContext),
			Vars:        f.Vars,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return &event.Stacktrace{Frames: out}
}

func lines(in []flexString) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, l := range in {
		out[i] = truncate(string(l), maxShortLength*4)
	}
	return out
}

type rawSDK struct {
	Name    flexString `json:"name"`
	Version flexString `json:"version"`
}

type rawUser struct {
	ID        flexString     `json:"id"`
	Email     flexString     `json:"email"`
	Username  flexString     `json:"username"`
	Name      flexString     `json:"name"`
	IPAddress flexString     `json:"ip_address"`
	Segment   flexString     `json:"segment"`
	Data      map[string]any `json:"data"`
}

func (u rawUser) convert() *event.User {
	out := &event.User{
		ID:        truncate(string(u.ID), 128),
		Email:     truncate(string(u.Email), maxShortLength),
		Username:  truncate(string(u.Username), 128),
		Name:      truncate(string(u.Name), 128),
		IPAddress: truncate(string(u.IPAddress), 64),
		Segment:   truncate(string(u.Segment), 128),
		Data:      u.Data,
	}
	if out.ID == "" && out.Email == "" && out.Username == "" && out.Name == "" && out.IPAddress == "" &&
		out.Segment == "" && len(out.Data) == 0 {
		return nil
	}
	return out
}

func tags(raw json.RawMessage) map[string]string { return pairs(raw, maxTagValueLength) }

// pairs reads an object or a list of [key, value] pairs, the two forms SDKs use for tags,
// headers and query strings.
func pairs(raw json.RawMessage, valueLimit int) map[string]string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	var kvs [][2]flexString
	if raw[0] == '{' {
		var m map[string]flexString
		if json.Unmarshal(raw, &m) != nil {
			return nil
		}
		for k, v := range m {
			kvs = append(kvs, [2]flexString{flexString(k), v})
		}
	} else {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return nil
		}
		for _, item := range list {
			var pair []flexString
			if json.Unmarshal(item, &pair) == nil && len(pair) == 2 {
				kvs = append(kvs, [2]flexString{pair[0], pair[1]})
			}
		}
	}
	out := map[string]string{}
	for _, p := range kvs {
		k, v := strings.TrimSpace(string(p[0])), strings.TrimSpace(string(p[1]))
		if k == "" || v == "" || len(k) > maxTagKeyLength || len(out) >= maxTags {
			continue
		}
		out[k] = truncate(v, valueLimit)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type rawRequest struct {
	URL         flexString      `json:"url"`
	Method      flexString      `json:"method"`
	QueryString json.RawMessage `json:"query_string"`
	Headers     json.RawMessage `json:"headers"`
	Cookies     json.RawMessage `json:"cookies"`
	Data        any             `json:"data"`
	Env         json.RawMessage `json:"env"`
}

func (r rawRequest) convert() *event.Request {
	out := &event.Request{
		URL:         truncate(string(r.URL), maxMessageLength),
		Method:      truncate(strings.ToUpper(string(r.Method)), 16),
		QueryString: queryString(r.QueryString),
		Headers:     pairs(r.Headers, maxMessageLength),
		Cookies:     queryString(r.Cookies),
		Data:        r.Data,
		Env:         pairs(r.Env, maxMessageLength),
	}
	if out.URL == "" && out.Method == "" && out.QueryString == "" && len(out.Headers) == 0 && out.Data == nil {
		return nil
	}
	return out
}

// queryString reads a query string sent as a string, an object or a list of pairs.
func queryString(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	if raw[0] != '{' && raw[0] != '[' {
		var s flexString
		_ = json.Unmarshal(raw, &s)
		return truncate(strings.TrimPrefix(string(s), "?"), maxMessageLength)
	}
	m := pairs(raw, maxMessageLength)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k + "=" + m[k])
	}
	return truncate(b.String(), maxMessageLength)
}

func breadcrumbs(raw json.RawMessage, received time.Time) []event.Breadcrumb {
	type crumb struct {
		Timestamp json.RawMessage `json:"timestamp"`
		Type      flexString      `json:"type"`
		Category  flexString      `json:"category"`
		Message   flexString      `json:"message"`
		Level     flexString      `json:"level"`
		Data      map[string]any  `json:"data"`
	}
	items := values(raw)
	if len(items) > maxBreadcrumbs {
		items = items[len(items)-maxBreadcrumbs:]
	}
	var out []event.Breadcrumb
	for _, item := range items {
		var c crumb
		if json.Unmarshal(item, &c) != nil {
			continue
		}
		b := event.Breadcrumb{
			Type:     truncate(string(c.Type), 64),
			Category: truncate(string(c.Category), 128),
			Message:  truncate(string(c.Message), maxMessageLength),
			Data:     c.Data,
		}
		if c.Level != "" {
			b.Level = parseLevel(string(c.Level))
		}
		b.Timestamp = received.UTC()
		if t, ok := parseTimestamp(c.Timestamp); ok {
			b.Timestamp = t
		}
		out = append(out, b)
	}
	return out
}

var fingerprintVariable = regexp.MustCompile(`^\{\{\s*([\w.]+)\s*\}\}$`)

// fingerprintFields are the {{ variables }} a Sentry fingerprint may name. Any other is kept as
// a literal value.
var fingerprintFields = map[string]event.FingerprintField{
	"default":     event.FingerprintDefault,
	"transaction": event.FingerprintTransaction,
	"type":        event.FingerprintExceptionType,
	"error.type":  event.FingerprintExceptionType,
	"value":       event.FingerprintExceptionValue,
	"error.value": event.FingerprintExceptionValue,
	"message":     event.FingerprintMessage,
	"level":       event.FingerprintLevel,
	"logger":      event.FingerprintLogger,
}

func fingerprint(raw json.RawMessage) []event.FingerprintPart {
	var parts []flexString
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var out []event.FingerprintPart
	for _, p := range parts {
		if len(out) == maxFingerprintParts {
			break
		}
		s := truncate(string(p), maxShortLength)
		if s == "" {
			continue
		}
		if m := fingerprintVariable.FindStringSubmatch(s); m != nil {
			if field, ok := fingerprintFields[strings.ToLower(m[1])]; ok {
				out = append(out, event.FingerprintPart{Field: field})
				continue
			}
		}
		out = append(out, event.FingerprintPart{Value: s})
	}
	return out
}

// truncate cuts s to at most limit bytes without splitting a UTF-8 sequence, and drops
// invalid UTF-8 so stored text is always valid.
func truncate(s string, limit int) string {
	// Postgres text cannot hold NUL, and one such value would fail the whole write batch.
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
