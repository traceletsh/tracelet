package sentry

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/traceletsh/tracelet/internal/event"
)

var received = time.Date(2026, 12, 17, 22, 50, 0, 0, time.UTC)

// fixturesRecorded is when the first fixtures were recorded; none can be older.
var fixturesRecorded = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

// fixtureEvents returns every event payload the recorded SDKs sent, by fixture name.
func fixtureEvents(t testing.TB) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, f := range loadFixtures(t) {
		body := f.Decoded(t)
		if !f.IsEnvelope() {
			out[f.Name] = body
			continue
		}
		env, err := ParseEnvelope(body)
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		for _, item := range env.Items {
			if item.Type == "event" {
				out[f.Name] = item.Payload
			}
		}
	}
	return out
}

func normalize(t *testing.T, payload string) *event.Event {
	t.Helper()
	e, err := Normalize([]byte(payload), 7, received)
	if err != nil {
		t.Fatalf("Normalize(%s): %v", payload, err)
	}
	return e
}

func TestNormalizeFixtures(t *testing.T) {
	events := fixtureEvents(t)
	// Errors and messages from every SDK, including the legacy store endpoint.
	for _, name := range []string{"go-1", "go-2", "go-3", "go-5", "node-4", "node-5", "python-1", "python-2", "python-4", "python-v1-1", "python-v1-2"} {
		if events[name] == nil {
			t.Fatalf("fixture %s has no event", name)
		}
	}
	for name, payload := range events {
		t.Run(name, func(t *testing.T) {
			e, err := Normalize(payload, 7, received)
			if err != nil {
				t.Fatal(err)
			}
			if e.ProjectID != 7 || e.Source != event.SourceSentry || e.Platform == "" || e.EventID == "" {
				t.Errorf("event = %+v", e)
			}
			if e.Timestamp.Before(fixturesRecorded) || e.Timestamp.After(time.Now()) {
				t.Errorf("timestamp = %v, want the recorded time", e.Timestamp)
			}
			if e.Release != "shop@1.4.2" || e.Environment != "production" {
				t.Errorf("release %q, environment %q", e.Release, e.Environment)
			}
			if e.User == nil || e.User.ID != "42" || e.User.Email != "jane@example.com" {
				t.Errorf("user = %+v", e.User)
			}
			if e.Tags["customer.plan"] != "pro" {
				t.Errorf("tags = %v", e.Tags)
			}
			if len(e.Breadcrumbs) == 0 || e.Breadcrumbs[0].Message != "Loaded cart" {
				t.Errorf("breadcrumbs = %+v", e.Breadcrumbs)
			}
			if e.SDK == nil || e.SDK.Name == "" || e.SDK.Version == "" {
				t.Errorf("sdk = %+v", e.SDK)
			}
			if e.Message == "" && len(e.Exceptions) == 0 {
				t.Error("neither message nor exception")
			}
			for _, x := range e.Exceptions {
				if x.Stacktrace == nil || len(x.Stacktrace.Frames) == 0 {
					t.Errorf("exception %q without frames", x.Type)
				}
			}
			// What is stored must survive encoding.
			b, err := event.Encode(e)
			if err != nil {
				t.Fatal(err)
			}
			back, err := event.Decode(b)
			if err != nil || back.EventID != e.EventID || back.Message != e.Message || len(back.Exceptions) != len(e.Exceptions) {
				t.Fatalf("round trip = %+v, %v", back, err)
			}
		})
	}

	py := normalize(t, string(events["python-1"]))
	x := py.Exceptions[len(py.Exceptions)-1]
	if x.Type != "ZeroDivisionError" || x.Value != "division by zero" || x.Mechanism == nil || x.Mechanism.Handled == nil || !*x.Mechanism.Handled {
		t.Errorf("python exception = %+v", x)
	}
	if f := x.Stacktrace.Frames[len(x.Stacktrace.Frames)-1]; f.Function != "checkout" || f.Module != "__main__" || f.Lineno != 44 || !f.IsInApp() || f.ContextLine == "" {
		t.Errorf("python frame = %+v", f)
	}
	if py.TraceID == "" || py.SpanID == "" {
		t.Errorf("trace = %q/%q", py.TraceID, py.SpanID)
	}
	if msg := normalize(t, string(events["python-2"])); msg.Message != "Payment provider responded slowly" || msg.Level != event.LevelWarning || msg.Stacktrace == nil {
		t.Errorf("python message = %+v", msg)
	}
	if node := normalize(t, string(events["node-4"])); node.Timestamp.Year() != 2026 || node.Exceptions[0].Type != "TypeError" {
		t.Errorf("node event = %+v", node)
	}
	if synthetic := normalize(t, string(events["node-5"])); !synthetic.Exceptions[0].Mechanism.Synthetic {
		t.Errorf("node message exception should be synthetic: %+v", synthetic.Exceptions[0])
	}
	if inTx := normalize(t, string(events["go-3"])); inTx.TraceID == "" || inTx.SpanID == "" {
		t.Errorf("go error in a transaction has trace %q, span %q", inTx.TraceID, inTx.SpanID)
	}
	if gofatal := normalize(t, string(events["go-5"])); gofatal.Level != event.LevelFatal || gofatal.Exceptions[0].Type != "runtime.plainError" {
		t.Errorf("go panic = %+v", gofatal)
	}
}

func TestNormalizeShapes(t *testing.T) {
	t.Run("timestamps", func(t *testing.T) {
		for raw, want := range map[string]time.Time{
			`1797547638.015`:                time.Date(2026, 12, 17, 22, 47, 18, 15e6, time.UTC),
			`"1797547638"`:                  time.Date(2026, 12, 17, 22, 47, 18, 0, time.UTC),
			`"2026-12-17T22:47:20.365374Z"`: time.Date(2026, 12, 17, 22, 47, 20, 365374e3, time.UTC),
			`"2026-12-17T23:47:20+01:00"`:   time.Date(2026, 12, 17, 22, 47, 20, 0, time.UTC),
			`"2026-12-17T22:47:20.5"`:       time.Date(2026, 12, 17, 22, 47, 20, 5e8, time.UTC),
			`"yesterday"`:                   received,
			`-5`:                            received,
			`"2027-01-01T00:00:00Z"`:        time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
			`{"seconds": 1}`:                received,
		} {
			if got := normalize(t, `{"timestamp":`+raw+`}`).Timestamp; !got.Equal(want) {
				t.Errorf("timestamp %s = %v, want %v", raw, got, want)
			}
		}
		if got := normalize(t, `{}`).Timestamp; !got.Equal(received) {
			t.Errorf("missing timestamp = %v", got)
		}
	})

	t.Run("debug images", func(t *testing.T) {
		e := normalize(t, `{"dist":"web","debug_meta":{"images":[
			{"type":"sourcemap","code_file":"https://a.example/app.js","debug_id":"abe13fc1-ad2a-4231-9c05-9b75d9b2c044"},
			{"type":"macho","code_file":"/usr/lib/libc.dylib","debug_id":"f59daf65-068a-5e3f-985d-fce18ec0a37e"},
			{"type":"sourcemap","code_file":"https://a.example/vendor.js"},
			"nonsense"
		]}}`)
		want := []event.DebugImage{{Type: "sourcemap", CodeFile: "https://a.example/app.js", DebugID: "abe13fc1-ad2a-4231-9c05-9b75d9b2c044"}}
		if e.Dist != "web" || len(e.DebugImages) != 1 || e.DebugImages[0] != want[0] {
			t.Errorf("dist %q, images %+v", e.Dist, e.DebugImages)
		}
		if e := normalize(t, `{"debug_meta":"broken"}`); e.DebugImages != nil {
			t.Errorf("broken debug_meta = %+v", e.DebugImages)
		}
	})

	t.Run("levels", func(t *testing.T) {
		for raw, want := range map[string]event.Level{
			"fatal": event.LevelFatal, "critical": event.LevelFatal, "error": event.LevelError,
			"WARNING": event.LevelWarning, "warn": event.LevelWarning, "info": event.LevelInfo, "log": event.LevelInfo,
			"debug": event.LevelDebug, "": event.LevelError, "nonsense": event.LevelError,
		} {
			if got := normalize(t, `{"level":"`+raw+`"}`).Level; got != want {
				t.Errorf("level %q = %q, want %q", raw, got, want)
			}
		}
	})

	t.Run("messages", func(t *testing.T) {
		for raw, want := range map[string][2]string{
			`{"message":"plain"}`: {"plain", ""},
			`{"message":{"formatted":"User 4 failed","message":"User %s failed"}}`:         {"User 4 failed", "User %s failed"},
			`{"logentry":{"message":"User %s failed","params":["4"]},"message":"ignored"}`: {"ignored", "User %s failed"},
			`{"logentry":{"formatted":"User 4 failed","message":"User %s failed"}}`:        {"User 4 failed", "User %s failed"},
			`{"logentry":{"message":"same"}}`:                                              {"same", ""},
			`{"message":42}`:                                                               {"42", ""},
		} {
			e := normalize(t, raw)
			if e.Message != want[0] || e.MessageTemplate != want[1] {
				t.Errorf("%s: message %q, template %q; want %q, %q", raw, e.Message, e.MessageTemplate, want[0], want[1])
			}
		}
	})

	t.Run("exceptions", func(t *testing.T) {
		for raw, wantTypes := range map[string]string{
			`{"exception":{"values":[{"type":"A"},{"type":"B","value":"b"}]}}`: "A,B",
			`{"exception":[{"type":"A"}]}`:                                     "A",
			`{"exception":{"type":"Single","value":"x"}}`:                      "Single",
			`{"sentry.interfaces.Exception":{"type":"Old","value":"x"}}`:       "Old",
			`{"exception":{"values":[{},"junk",{"type":"Kept"}]}}`:             "Kept",
			`{"exception":"nonsense"}`:                                         "",
		} {
			var types []string
			for _, x := range normalize(t, raw).Exceptions {
				types = append(types, x.Type)
			}
			if got := strings.Join(types, ","); got != wantTypes {
				t.Errorf("%s: types %q, want %q", raw, got, wantTypes)
			}
		}
		var chain []string
		for i := range 40 {
			chain = append(chain, `{"type":"E`+string(rune('a'+i%26))+`"}`)
		}
		if n := len(normalize(t, `{"exception":[`+strings.Join(chain, ",")+`]}`).Exceptions); n != maxExceptions {
			t.Errorf("long chain kept %d exceptions", n)
		}
	})

	t.Run("frames", func(t *testing.T) {
		e := normalize(t, `{"exception":[{"type":"E","stacktrace":{"frames":[
			{"function":"a","lineno":"12","colno":3.0,"in_app":false},
			"junk",
			{"function":"b","module":"m","lineno":1e12,"pre_context":["x",1],"vars":{"k":1}}
		]}}]}`)
		frames := e.Exceptions[0].Stacktrace.Frames
		if len(frames) != 2 || frames[0].Lineno != 12 || frames[0].Colno != 3 || frames[0].InApp == nil || *frames[0].InApp {
			t.Fatalf("frames = %+v", frames)
		}
		if frames[1].Lineno != 0 || frames[1].InApp != nil || len(frames[1].PreContext) != 2 || frames[1].Vars["k"] != float64(1) {
			t.Errorf("frame = %+v", frames[1])
		}
		var many []string
		for range 300 {
			many = append(many, `{"function":"f"}`)
		}
		many = append(many, `{"function":"last"}`)
		long := normalize(t, `{"exception":[{"type":"E","stacktrace":{"frames":[`+strings.Join(many, ",")+`]}}]}`)
		kept := long.Exceptions[0].Stacktrace.Frames
		if len(kept) != maxFrames || kept[len(kept)-1].Function != "last" {
			t.Errorf("kept %d frames ending %q, want the %d nearest the error", len(kept), kept[len(kept)-1].Function, maxFrames)
		}
	})

	t.Run("threads", func(t *testing.T) {
		for raw, want := range map[string]string{
			`{"threads":{"values":[{"stacktrace":{"frames":[{"function":"first"}]}},{"crashed":true,"stacktrace":{"frames":[{"function":"crashed"}]}}]}}`: "crashed",
			`{"threads":[{"stacktrace":{"frames":[{"function":"first"}]}},{"current":true,"stacktrace":{"frames":[{"function":"current"}]}}]}`:            "current",
			`{"threads":[{"crashed":true},{"stacktrace":{"frames":[{"function":"only"}]}}]}`:                                                              "only",
			`{"stacktrace":{"frames":[{"function":"top"}]},"threads":[{"crashed":true,"stacktrace":{"frames":[{"function":"t"}]}}]}`:                      "top",
		} {
			st := normalize(t, raw).Stacktrace
			if st == nil || st.Frames[0].Function != want {
				t.Errorf("%s: stacktrace %+v, want %s", raw, st, want)
			}
		}
		if st := normalize(t, `{"threads":[{"id":1}]}`).Stacktrace; st != nil {
			t.Errorf("threads without frames gave %+v", st)
		}
	})

	t.Run("tags", func(t *testing.T) {
		for raw, want := range map[string]map[string]string{
			`{"tags":{"a":"1","n":2,"b":true,"empty":"","obj":{}}}`: {"a": "1", "n": "2", "b": "true"},
			`{"tags":[["a","1"],["b",2],["bad"],"junk"]}`:           {"a": "1", "b": "2"},
			`{"tags":"nope"}`: nil,
		} {
			got := normalize(t, raw).Tags
			if len(got) != len(want) {
				t.Errorf("%s: tags %v, want %v", raw, got, want)
				continue
			}
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%s: tags %v, want %v", raw, got, want)
				}
			}
		}
		long := normalize(t, `{"tags":{"k":"`+strings.Repeat("v", 500)+`","`+strings.Repeat("k", 300)+`":"v"}}`).Tags
		if len(long["k"]) != maxTagValueLength || len(long) != 1 {
			t.Errorf("long tags = %d values, %d chars", len(long), len(long["k"]))
		}
	})

	t.Run("user", func(t *testing.T) {
		if u := normalize(t, `{"user":{"id":42,"ip_address":"10.0.0.1"}}`).User; u == nil || u.ID != "42" || u.IPAddress != "10.0.0.1" {
			t.Errorf("user = %+v", u)
		}
		for _, raw := range []string{`{"user":{}}`, `{"user":"bob"}`, `{"user":null}`} {
			if u := normalize(t, raw).User; u != nil {
				t.Errorf("%s: user = %+v", raw, u)
			}
		}
		if k := (&event.User{Email: "a@b.c", IPAddress: "1.2.3.4"}).Key(); k != "email:a@b.c" {
			t.Errorf("Key = %q", k)
		}
	})

	t.Run("request", func(t *testing.T) {
		r := normalize(t, `{"request":{"url":"https://x/y","method":"post","query_string":{"b":"2","a":"1"},
			"headers":[["User-Agent","`+strings.Repeat("u", 300)+`"],["Accept","*/*"]],"data":{"k":"v"}}}`).Request
		if r == nil || r.Method != http.MethodPost || r.QueryString != "a=1&b=2" || r.Headers["Accept"] != "*/*" ||
			len(r.Headers["User-Agent"]) != 300 || r.Data == nil {
			t.Errorf("request = %+v", r)
		}
		if r := normalize(t, `{"request":{"query_string":"?a=1"}}`).Request; r == nil || r.QueryString != "a=1" {
			t.Errorf("request = %+v", r)
		}
		if r := normalize(t, `{"request":{}}`).Request; r != nil {
			t.Errorf("empty request = %+v", r)
		}
	})

	t.Run("breadcrumbs", func(t *testing.T) {
		e := normalize(t, `{"breadcrumbs":[{"message":"a","level":"warn","timestamp":1797547638},{"message":"b"},"junk"]}`)
		if len(e.Breadcrumbs) != 2 || e.Breadcrumbs[0].Level != event.LevelWarning || e.Breadcrumbs[0].Timestamp.Year() != 2026 ||
			!e.Breadcrumbs[1].Timestamp.Equal(received) || e.Breadcrumbs[1].Level != "" {
			t.Errorf("breadcrumbs = %+v", e.Breadcrumbs)
		}
		var many []string
		for range 150 {
			many = append(many, `{"message":"x"}`)
		}
		many = append(many, `{"message":"newest"}`)
		kept := normalize(t, `{"breadcrumbs":{"values":[`+strings.Join(many, ",")+`]}}`).Breadcrumbs
		if len(kept) != maxBreadcrumbs || kept[len(kept)-1].Message != "newest" {
			t.Errorf("kept %d breadcrumbs", len(kept))
		}
	})

	t.Run("fingerprint", func(t *testing.T) {
		fp := normalize(t, `{"fingerprint":["{{ default }}","{{error.TYPE}}",42,"",{"x":1},"db","{{ unknown }}"]}`).Fingerprint
		want := []event.FingerprintPart{
			{Field: event.FingerprintDefault}, {Field: event.FingerprintExceptionType},
			{Value: "42"}, {Value: "db"}, {Value: "{{ unknown }}"},
		}
		if !slices.Equal(fp, want) {
			t.Errorf("fingerprint = %+v", fp)
		}
		if fp := normalize(t, `{"fingerprint":"one"}`).Fingerprint; fp != nil {
			t.Errorf("fingerprint = %q", fp)
		}
	})

	t.Run("defaults and limits", func(t *testing.T) {
		e := normalize(t, `{"event_id":"FC6D8C0C-43FC-4630-AD85-0EE518F1B9D0","message":"`+strings.Repeat("é", maxMessageLength)+"\xff\"}")
		if e.EventID != "fc6d8c0c43fc4630ad850ee518f1b9d0" || e.Platform != "other" || e.Level != event.LevelError {
			t.Errorf("event = %+v", e)
		}
		if len(e.Message) > maxMessageLength || !utf8.ValidString(e.Message) {
			t.Errorf("message is %d bytes, valid %v", len(e.Message), utf8.ValidString(e.Message))
		}
		if e := normalize(t, `{"event_id":"nope","platform":"python","contexts":{"trace":{"trace_id":"abc","span_id":5}}}`); e.EventID != "" || e.TraceID != "" || e.SpanID != "" {
			t.Errorf("event = %+v", e)
		}
		e = normalize(t, `{"contexts":{"trace":{"trace_id":"3C4C70B7-20D7-4131-BDA3-BEBF9A5A3CD2","span_id":"B9C7CCE120B20FDD"}}}`)
		if e.TraceID != "3c4c70b720d74131bda3bebf9a5a3cd2" || e.SpanID != "b9c7cce120b20fdd" {
			t.Errorf("trace %q, span %q", e.TraceID, e.SpanID)
		}
	})
}

func TestNormalizeRejectsNonObjects(t *testing.T) {
	for _, raw := range []string{``, `null`, `[]`, `"x"`, `{"a":`} {
		if _, err := Normalize([]byte(raw), 1, received); err == nil {
			t.Errorf("Normalize(%q) accepted", raw)
		}
	}
}

func FuzzNormalize(f *testing.F) {
	for _, payload := range fixtureEvents(f) {
		f.Add(payload)
	}
	f.Add([]byte(`{"exception":{"values":[{"stacktrace":{"frames":[{}]}}]},"threads":[{}],"tags":[[1,2]]}`))
	f.Fuzz(func(t *testing.T, payload []byte) {
		e, err := Normalize(payload, 1, received)
		if err != nil {
			return
		}
		if _, err := json.Marshal(e); err != nil {
			t.Fatalf("normalized event does not encode: %v", err)
		}
		if !utf8.ValidString(e.Message) || len(e.Message) > maxMessageLength {
			t.Fatalf("message %q", e.Message)
		}
	})
}
