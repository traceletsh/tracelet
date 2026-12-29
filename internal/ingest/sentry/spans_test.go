package sentry

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/span"
)

// fixtureSpans returns the spans of each fixture that has any.
func fixtureSpans(t *testing.T) map[string][]span.Span {
	t.Helper()
	out := map[string][]span.Span{}
	for _, f := range loadFixtures(t) {
		if !f.IsEnvelope() {
			continue
		}
		env, err := ParseEnvelope(f.Decoded(t))
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range env.Items {
			switch it.Type {
			case "span":
				out[f.Name] = append(out[f.Name], spanItems(it.Payload, defaultMaxSpans)...)
			case "transaction":
				out[f.Name] = append(out[f.Name], transaction(it.Payload, defaultMaxSpans)...)
			}
		}
	}
	return out
}

func TestSpanFixtures(t *testing.T) {
	all := fixtureSpans(t)
	// Streamed spans from the JavaScript and Python SDKs, and a transaction from the Go SDK:
	// each a request with one database query.
	for _, name := range []string{"node-1", "python-3", "go-4"} {
		t.Run(name, func(t *testing.T) {
			spans := all[name]
			if len(spans) != 2 {
				t.Fatalf("%d spans: %+v", len(spans), spans)
			}
			var root, query span.Span
			for _, s := range spans {
				if s.IsSegment {
					root = s
				} else {
					query = s
				}
			}
			if root.Name != "POST /orders" || root.Kind != span.KindServer || root.Op != "http.server" ||
				root.SegmentID != root.SpanID || root.Release != "shop@1.4.2" || root.Environment != "production" {
				t.Errorf("root = %+v", root)
			}
			if !strings.HasPrefix(query.Name, "SELECT * FROM orders") || query.Kind != span.KindClient ||
				query.ParentSpanID != root.SpanID || query.SegmentID != root.SpanID || query.TraceID != root.TraceID {
				t.Errorf("query = %+v", query)
			}
			if root.Resource["sentry.sdk.name"] == nil || query.Resource != nil {
				t.Errorf("resource on root %v, on query %v", root.Resource, query.Resource)
			}
			if root.Start.IsZero() || root.Duration <= 0 || query.Start.Before(root.Start) {
				t.Errorf("root %v+%v, query %v+%v", root.Start, root.Duration, query.Start, query.Duration)
			}
			for _, s := range spans {
				for _, k := range promotedAttributes {
					if _, ok := s.Attributes[k]; ok {
						t.Errorf("%s keeps %s as an attribute", s.Name, k)
					}
				}
			}
		})
	}
	tx := all["go-4"]
	if tx[0].Status != span.StatusError || tx[0].StatusMessage != "not_found" {
		t.Errorf("go transaction status %q %q", tx[0].Status, tx[0].StatusMessage)
	}
	if inTx := normalize(t, string(fixtureEvents(t)["go-3"])); inTx.TraceID != tx[0].TraceID || inTx.SpanID != tx[0].SpanID {
		t.Errorf("error in the transaction has trace %s/%s, transaction %s/%s", inTx.TraceID, inTx.SpanID, tx[0].TraceID, tx[0].SpanID)
	}
}

func TestStreamedSpans(t *testing.T) {
	item := func(spans ...string) []byte {
		return []byte(`{"version":2,"items":[` + strings.Join(spans, ",") + `]}`)
	}
	valid := `{"trace_id":"3C4C70B720D74131BDA3BEBF9A5A3CD2","span_id":"bf0c9efa8dd36e46","name":" GET /cart ","status":"error",
		"is_segment":true,"start_timestamp":1798576405.5,"end_timestamp":1798576405.75,
		"links":[{"trace_id":"99276425506fdfa827a16df1920a9e6e","span_id":"ade93de1ef633e49","attributes":{"sentry.link.type":{"value":"previous_trace","type":"string"}}},{"trace_id":"x","span_id":"y"}],
		"attributes":{
			"sentry.op":{"value":"http.server","type":"string"},
			"sentry.status.message":{"value":"internal_error","type":"string"},
			"sentry.release":{"value":"shop@2.0.0","type":"string"},
			"sentry.environment":{"value":"staging","type":"string"},
			"http.response.status_code":{"value":500,"type":"integer"},
			"cache.hit":{"value":false,"type":"boolean"},
			"http.request.header.accept":{"value":["*/*"],"type":"array"},
			"browser.name":{"value":"Firefox","type":"string"},
			"browser.web_vital.lcp.value":{"value":1200.5,"type":"double"},
			"bad":{"type":"string"}
		}}`
	got := spanItems(item(valid,
		`{"trace_id":"nope","span_id":"bf0c9efa8dd36e46","start_timestamp":1}`,
		`{"trace_id":"3c4c70b720d74131bda3bebf9a5a3cd2","span_id":"0000000000000000","start_timestamp":1}`,
		`{"trace_id":"3c4c70b720d74131bda3bebf9a5a3cd2","span_id":"8b6cfcaf7292782a"}`,
		`{"trace_id":"3c4c70b720d74131bda3bebf9a5a3cd2","span_id":"8b6cfcaf7292782a","parent_span_id":"bf0c9efa8dd36e46",
			"start_timestamp":1798576405.6,"end_timestamp":1798576405.0,
			"attributes":{"sentry.segment.id":{"value":"bf0c9efa8dd36e46","type":"string"},"browser.name":{"value":"Firefox","type":"string"}}}`,
	), defaultMaxSpans)
	if len(got) != 2 {
		t.Fatalf("kept %d spans, want the two valid ones: %+v", len(got), got)
	}
	root, child := got[0], got[1]
	if root.TraceID != "3c4c70b720d74131bda3bebf9a5a3cd2" || root.Name != "GET /cart" || root.Kind != span.KindServer ||
		root.Status != span.StatusError || root.StatusMessage != "internal_error" || root.Release != "shop@2.0.0" ||
		root.Environment != "staging" || root.Duration != 250*time.Millisecond || root.SegmentID != root.SpanID {
		t.Errorf("root = %+v", root)
	}
	if root.Attributes["http.response.status_code"] != json.Number("500") || root.Attributes["cache.hit"] != false ||
		len(root.Attributes["http.request.header.accept"].([]any)) != 1 || root.Attributes["browser.web_vital.lcp.value"] == nil {
		t.Errorf("attributes = %v", root.Attributes)
	}
	if _, ok := root.Attributes["bad"]; ok {
		t.Error("kept an attribute without a value")
	}
	if root.Resource["browser.name"] != "Firefox" || root.Attributes["browser.name"] != nil {
		t.Errorf("resource %v", root.Resource)
	}
	if len(root.Links) != 1 || root.Links[0].SpanID != "ade93de1ef633e49" || root.Links[0].Attributes["sentry.link.type"] != "previous_trace" {
		t.Errorf("links = %+v", root.Links)
	}
	if child.Name != "span" || child.Kind != span.KindInternal || child.Status != span.StatusUnset || child.Duration != 0 ||
		child.SegmentID != root.SpanID || child.Resource != nil || child.Attributes["browser.name"] != nil {
		t.Errorf("child = %+v", child)
	}

	many := make([]string, 5)
	for i := range many {
		many[i] = valid
	}
	if n := len(spanItems(item(many...), 3)); n != 3 {
		t.Errorf("kept %d spans of 5 with a limit of 3", n)
	}
	for _, bad := range []string{`nope`, `{"items":"x"}`, `[]`} {
		if got := spanItems([]byte(bad), defaultMaxSpans); got != nil {
			t.Errorf("spanItems(%s) = %+v", bad, got)
		}
	}
}

func TestStandaloneSpan(t *testing.T) {
	got := spanItems([]byte(`{"trace_id":"3c4c70b720d74131bda3bebf9a5a3cd2","span_id":"8b6cfcaf7292782a",
		"segment_id":"bf0c9efa8dd36e46","op":"ui.interaction.click","description":"body > button",
		"start_timestamp":1798576405.1,"timestamp":1798576405.3,"origin":"auto.http.browser.inp",
		"data":{"sentry.exclusive_time":120},"measurements":{"inp":{"value":200,"unit":"millisecond"}}}`), defaultMaxSpans)
	if len(got) != 1 {
		t.Fatalf("spans = %+v", got)
	}
	s := got[0]
	if s.Name != "body > button" || s.Op != "ui.interaction.click" || s.SegmentID != "bf0c9efa8dd36e46" || s.IsSegment ||
		s.Attributes["browser.web_vital.inp.value"] != json.Number("200") || s.Attributes["sentry.origin"] != "auto.http.browser.inp" {
		t.Errorf("span = %+v", s)
	}
}

func TestTransactions(t *testing.T) {
	tx := func(fields, spans string) []span.Span {
		return transaction([]byte(`{"type":"transaction","transaction":"/checkout","platform":"javascript","server_name":"web-1",
			"start_timestamp":"2026-12-29T10:00:00.000000Z","timestamp":1798538400.5,"release":"web@3.2.0","environment":"production",
			"dist":"7","tags":{"customer.plan":"pro"},"user":{"id":"42","email":"jane@example.com"},
			"request":{"url":"https://shop.example.com/checkout","method":"get"},
			"sdk":{"name":"sentry.javascript.browser","version":"8.55.0"},
			"measurements":{"lcp":{"value":900},"frames_slow":{"value":2}},
			"transaction_info":{"source":"route"},
			"contexts":{"browser":{"name":"Chrome","version":"140","type":"browser"},"os":{"name":"Linux"},
				"trace":{"trace_id":"3c4c70b720d74131bda3bebf9a5a3cd2","span_id":"bf0c9efa8dd36e46","op":"pageload","status":"deadline_exceeded","origin":"auto.pageload"}}`+
			fields+`,"spans":[`+spans+`]}`), 3)
	}
	child := func(id string) string {
		return `{"span_id":"` + id + `","parent_span_id":"bf0c9efa8dd36e46","op":"http.client","description":"GET /api/cart",
			"status":"ok","start_timestamp":1798538400.1,"timestamp":1798538400.2,"data":{"http.response.status_code":200},"tags":{"region":"eu"}}`
	}
	got := tx("", child("8b6cfcaf7292782a")+","+`{"span_id":"bad"}`+","+child("ab846bf1d14b50d5")+","+child("ade93de1ef633e49"))
	if len(got) != 3 {
		t.Fatalf("kept %d spans, want the root and two children: %+v", len(got), got)
	}
	root := got[0]
	if root.Name != "/checkout" || root.Op != "pageload" || !root.IsSegment || root.SegmentID != root.SpanID ||
		root.Status != span.StatusError || root.StatusMessage != "deadline_exceeded" || root.Duration != 500*time.Millisecond ||
		root.Release != "web@3.2.0" || root.Environment != "production" {
		t.Errorf("root = %+v", root)
	}
	for k, want := range map[string]any{
		"customer.plan": "pro", "user.id": "42", "user.email": "jane@example.com", "url.full": "https://shop.example.com/checkout",
		"http.request.method": "GET", "sentry.dist": "7", "sentry.segment.name.source": "route", "sentry.origin": "auto.pageload",
		"browser.web_vital.lcp.value": json.Number("900"), "sentry.measurement.frames_slow": json.Number("2"),
		"tracelet.dropped_spans": 2,
	} {
		if root.Attributes[k] != want {
			t.Errorf("attribute %s = %v, want %v", k, root.Attributes[k], want)
		}
	}
	for k, want := range map[string]any{
		"host.name": "web-1", "sentry.platform": "javascript", "sentry.sdk.name": "sentry.javascript.browser",
		"browser.name": "Chrome", "os.name": "Linux",
	} {
		if root.Resource[k] != want {
			t.Errorf("resource %s = %v, want %v", k, root.Resource[k], want)
		}
	}
	if _, ok := root.Resource["browser.type"]; ok {
		t.Error("resource keeps the context type")
	}
	c := got[1]
	if c.TraceID != root.TraceID || c.SegmentID != root.SpanID || c.IsSegment || c.Name != "GET /api/cart" ||
		c.Kind != span.KindClient || c.Status != span.StatusOK || c.Release != "web@3.2.0" ||
		c.Attributes["region"] != "eu" || c.Duration != 100*time.Millisecond {
		t.Errorf("child = %+v", c)
	}

	for _, bad := range []string{
		`{"transaction":"x","start_timestamp":1,"contexts":{}}`,
		`{"transaction":"x","start_timestamp":1,"contexts":{"trace":{"trace_id":"3c4c70b720d74131bda3bebf9a5a3cd2"}}}`,
		`{"transaction":"x","contexts":{"trace":{"trace_id":"3c4c70b720d74131bda3bebf9a5a3cd2","span_id":"bf0c9efa8dd36e46"}}}`,
		`not json`,
	} {
		if got := transaction([]byte(bad), defaultMaxSpans); got != nil {
			t.Errorf("transaction(%s) = %+v", bad, got)
		}
	}
}

func TestKindForOp(t *testing.T) {
	for op, want := range map[string]span.Kind{
		"http.server": span.KindServer, "http.client": span.KindClient, "db.query": span.KindClient,
		"cache.get": span.KindClient, "queue.publish": span.KindProducer, "queue.process": span.KindConsumer,
		"pageload": span.KindInternal, "": span.KindInternal,
	} {
		if got := span.KindForOp(op); got != want {
			t.Errorf("KindForOp(%q) = %q, want %q", op, got, want)
		}
	}
}
