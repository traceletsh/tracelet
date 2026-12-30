package grouping

import (
	"strings"
	"testing"

	"github.com/traceletsh/tracelet/internal/event"
)

func TestNormalizeMessage(t *testing.T) {
	for in, want := range map[string]string{
		"User 41 not found": "User <int> not found",
		"took 3.25s":        "took <float>s",
		"order 6f1c9a2e-41d2-4b8a-9b55-0c3f1b8e2a10 failed":      "order <uuid> failed",
		"order 6f1c9a2e41d24b8a9b550c3f1b8e2a10 failed":          "order <uuid> failed",
		"mail to jane.doe+x@example.co.uk bounced":               "mail to <email> bounced",
		"at 2026-12-17T22:47:20.365Z and 2026-12-17":             "at <date> and <date>",
		"timeout at 22:47:20":                                    "timeout at <time>",
		"connect 10.0.0.12:5432 refused":                         "connect <ip> refused",
		"pointer 0xc000123abc":                                   "pointer <hex>",
		"commit 3f9a1c2b7d not found":                            "commit <hex> not found",
		"deadbeefcafe is a word without digits":                  "deadbeefcafe is a word without digits",
		"KeyError: 'email'":                                      "KeyError: 'email'",
		"http2 and utf8 stay":                                    "http2 and utf8 stay",
		"Cannot read properties of undefined (reading 'reduce')": "Cannot read properties of undefined (reading 'reduce')",
		"": "",
	} {
		if got := NormalizeMessage(in); got != want {
			t.Errorf("NormalizeMessage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeFrames(t *testing.T) {
	for in, want := range map[string]string{
		"https://shop.example.com/static/app.3f9a1c2b.js?v=2#x": "static/app.<hash>.js",
		"webpack:///./src/cart.ts":                              "src/cart.ts",
		"app:///main.js":                                        "main.js",
		"/srv/app/node_modules/express/lib/router.js":           "node_modules/express/lib/router.js",
		"/usr/lib/python3.12/site-packages/django/core/x.py":    "site-packages/django/core/x.py",
		"chunk-5d2e7a91.js":                                     "chunk-<hash>.js",
		"/app/python_sdk.py":                                    "app/python_sdk.py",
	} {
		if got := normalizeFilename(in); got != want {
			t.Errorf("normalizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"main.func2":                   "main.func",
		"main.(*Server).Serve.gowrap1": "main.(*Server).Serve.gowrap",
		"com.shop.Cart$$Lambda$123/0x0000000801c0a2b0.apply": "com.shop.Cart$$Lambda.apply",
		"com.shop.Cart$$Lambda/0x0000000801c0a2b0.apply":     "com.shop.Cart$$Lambda.apply",
		"Cart$$EnhancerByCGLIB$$4f2a1b3c.total":              "Cart$$EnhancerByCGLIB.total",
		"handler at 0x7ff3a2b1":                              "handler at 0x",
		"checkout":                                           "checkout",
	} {
		if got := normalizeFunction(in); got != want {
			t.Errorf("normalizeFunction(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMarkInApp(t *testing.T) {
	no := false
	for _, tc := range []struct {
		frame event.Frame
		want  bool
	}{
		{event.Frame{AbsPath: "/app/cart.py"}, true},
		{event.Frame{Filename: "src/cart.ts"}, true},
		{event.Frame{Module: "com.shop.Cart"}, true},
		{event.Frame{AbsPath: "/app/node_modules/express/index.js"}, false},
		{event.Frame{AbsPath: "/usr/lib/python3.12/json/decoder.py"}, false},
		{event.Frame{AbsPath: "/venv/lib/python3.12/site-packages/requests/api.py"}, false},
		{event.Frame{Filename: "node:internal/modules/cjs/loader"}, false},
		{event.Frame{AbsPath: "/root/go/pkg/mod/github.com/x/y.go"}, false},
		{event.Frame{Module: "java.util.ArrayList"}, false},
		{event.Frame{Function: "anonymous"}, false},
		// The SDK's own decision always wins.
		{event.Frame{AbsPath: "/app/cart.py", InApp: &no}, false},
	} {
		e := &event.Event{Exceptions: []event.Exception{{Type: "E", Stacktrace: &event.Stacktrace{Frames: []event.Frame{tc.frame}}}}}
		MarkInApp(e)
		if got := e.Exceptions[0].Stacktrace.Frames[0].IsInApp(); got != tc.want {
			t.Errorf("in_app(%+v) = %v, want %v", tc.frame, got, tc.want)
		}
	}
}

func frame(module, function string, line int, inApp bool) event.Frame {
	return event.Frame{Module: module, Function: function, Lineno: line, InApp: &inApp, AbsPath: "/app/" + module + ".py"}
}

func exceptionEvent(typ, value string, frames ...event.Frame) *event.Event {
	return &event.Event{
		Platform:   "python",
		Level:      event.LevelError,
		Exceptions: []event.Exception{{Type: typ, Value: value, Stacktrace: &event.Stacktrace{Frames: frames}}},
	}
}

func TestGroupExceptions(t *testing.T) {
	base := Group(exceptionEvent("ZeroDivisionError", "division by zero",
		frame("site-packages/flask", "dispatch", 10, false),
		frame("shop.orders", "place_order", 49, true),
		frame("shop.cart", "checkout", 44, true),
	))
	same := map[string]*event.Event{
		"other line numbers": exceptionEvent("ZeroDivisionError", "division by zero",
			frame("site-packages/flask", "dispatch", 12, false),
			frame("shop.orders", "place_order", 60, true),
			frame("shop.cart", "checkout", 51, true)),
		"other value": exceptionEvent("ZeroDivisionError", "float division by zero",
			frame("site-packages/flask", "dispatch", 10, false),
			frame("shop.orders", "place_order", 49, true),
			frame("shop.cart", "checkout", 44, true)),
		"upgraded library frames": exceptionEvent("ZeroDivisionError", "division by zero",
			frame("site-packages/flask/app", "full_dispatch", 1, false),
			frame("site-packages/flask", "dispatch", 10, false),
			frame("shop.orders", "place_order", 49, true),
			frame("shop.cart", "checkout", 44, true)),
	}
	for name, e := range same {
		if got := Group(e).Hash; got != base.Hash {
			t.Errorf("%s: hash %s, want the same issue %s", name, got, base.Hash)
		}
	}
	different := map[string]*event.Event{
		"other type": exceptionEvent("ValueError", "division by zero",
			frame("shop.orders", "place_order", 49, true),
			frame("shop.cart", "checkout", 44, true)),
		"other function": exceptionEvent("ZeroDivisionError", "division by zero",
			frame("shop.orders", "place_order", 49, true),
			frame("shop.cart", "average", 44, true)),
		"other caller": exceptionEvent("ZeroDivisionError", "division by zero",
			frame("shop.reports", "monthly", 49, true),
			frame("shop.cart", "checkout", 44, true)),
	}
	for name, e := range different {
		if got := Group(e).Hash; got == base.Hash {
			t.Errorf("%s: grouped with the base issue", name)
		}
	}

	if base.Type != TypeError || base.Title != "ZeroDivisionError: division by zero" || base.Culprit != "shop.cart in checkout" {
		t.Errorf("result = %+v", base)
	}
	if base.Metadata.Type != "ZeroDivisionError" || base.Metadata.Function != "checkout" || base.Metadata.Filename != "/app/shop.cart.py" {
		t.Errorf("metadata = %+v", base.Metadata)
	}
	if strings.Join(base.Components, "|") != "exception|type:ZeroDivisionError|frame:shop.orders place_order|frame:shop.cart checkout" {
		t.Errorf("components = %q", base.Components)
	}
}

func TestGroupWithoutAppFrames(t *testing.T) {
	a := Group(exceptionEvent("TimeoutError", "", frame("lib.http", "send", 1, false), frame("lib.http", "recv", 2, false)))
	b := Group(exceptionEvent("TimeoutError", "", frame("lib.http", "send", 1, false), frame("lib.db", "query", 2, false)))
	if a.Hash == b.Hash {
		t.Error("with no application frames every frame should count")
	}
	if a.Culprit != "lib.http in recv" {
		t.Errorf("culprit = %q, want the frame nearest the error", a.Culprit)
	}
}

func TestGroupExceptionWithoutFrames(t *testing.T) {
	a := Group(&event.Event{Exceptions: []event.Exception{{Type: "KeyError", Value: "'user 41'"}}})
	b := Group(&event.Event{Exceptions: []event.Exception{{Type: "KeyError", Value: "'user 97'"}}})
	c := Group(&event.Event{Exceptions: []event.Exception{{Type: "KeyError", Value: "'email'"}}})
	if a.Hash != b.Hash || a.Hash == c.Hash {
		t.Errorf("value grouping: %s %s %s", a.Hash, b.Hash, c.Hash)
	}
	if a.Title != "KeyError: 'user 41'" || a.Culprit != "" {
		t.Errorf("result = %+v", a)
	}
}

func TestGroupChains(t *testing.T) {
	inner := event.Exception{Type: "IOError", Stacktrace: &event.Stacktrace{Frames: []event.Frame{frame("shop.files", "read", 1, true)}}}
	outer := event.Exception{Type: "ConfigError", Value: "cannot load", Stacktrace: &event.Stacktrace{Frames: []event.Frame{frame("shop.config", "load", 1, true)}}}
	chained := Group(&event.Event{Exceptions: []event.Exception{inner, outer}})
	alone := Group(&event.Event{Exceptions: []event.Exception{outer}})
	if chained.Hash == alone.Hash {
		t.Error("the cause should be part of the grouping")
	}
	if chained.Title != "ConfigError: cannot load" || chained.Culprit != "shop.config in load" {
		t.Errorf("title and culprit should come from the raised exception: %+v", chained)
	}
}

func TestGroupRootCause(t *testing.T) {
	cause := event.Exception{Type: "ValueError", Value: "card declined", Stacktrace: &event.Stacktrace{Frames: []event.Frame{frame("shop.pay", "charge", 1, true)}}}
	wrapper := func(fn string) event.Exception {
		return event.Exception{Type: "RuntimeError", Value: "failed", Stacktrace: &event.Stacktrace{Frames: []event.Frame{frame("shop.views", fn, 1, true)}}}
	}
	a := Group(&event.Event{RootCause: true, Exceptions: []event.Exception{cause, wrapper("checkout")}})
	b := Group(&event.Event{RootCause: true, Exceptions: []event.Exception{cause, wrapper("retry")}})
	alone := Group(&event.Event{RootCause: true, Exceptions: []event.Exception{cause}})
	if a.Hash != b.Hash || a.Hash != alone.Hash {
		t.Error("wrappers should not split a root cause's issue")
	}
	if a.Title != "ValueError: card declined" || a.Culprit != "shop.pay in charge" {
		t.Errorf("title and culprit should come from the root cause: %+v", a)
	}
	bare := event.Exception{Type: "ValueError", Value: "card declined"}
	if r := Group(&event.Event{RootCause: true, Transaction: "POST /checkout", Exceptions: []event.Exception{bare, wrapper("checkout"), wrapper("retry")}}); r.Culprit != "shop.views in checkout" {
		t.Errorf("a root cause without frames should take its nearest wrapper's: %+v", r)
	}
}

func TestGroupMessages(t *testing.T) {
	a := Group(&event.Event{Message: "Payment for order 41 failed"})
	b := Group(&event.Event{Message: "Payment for order 97 failed"})
	if a.Hash != b.Hash || a.Type != TypeMessage || a.Title != "Payment for order 41 failed" {
		t.Errorf("messages: %+v / %+v", a, b)
	}
	// A template groups exactly, whatever was filled in.
	c := Group(&event.Event{Message: "Payment for jane failed", MessageTemplate: "Payment for %s failed"})
	d := Group(&event.Event{Message: "Payment for bob failed", MessageTemplate: "Payment for %s failed"})
	if c.Hash != d.Hash || c.Hash == a.Hash {
		t.Errorf("templates: %s %s", c.Hash, d.Hash)
	}
	multi := Group(&event.Event{Message: "first line\nsecond line"})
	if multi.Title != "first line" {
		t.Errorf("title = %q", multi.Title)
	}
	long := Group(&event.Event{Message: strings.Repeat("é", 300)})
	if len(long.Title) > maxTitleLength+len("…") || !strings.HasSuffix(long.Title, "…") {
		t.Errorf("long title is %d bytes", len(long.Title))
	}
}

func TestGroupStacktraceWithoutException(t *testing.T) {
	withStack := func(msg string, fn string) *event.Event {
		return &event.Event{Message: msg, Stacktrace: &event.Stacktrace{Frames: []event.Frame{frame("shop.pay", fn, 1, true)}}}
	}
	a, b := Group(withStack("Payment slow: 3s", "charge")), Group(withStack("Payment slow: 9s and rising", "charge"))
	if a.Hash != b.Hash {
		t.Error("a message with application frames groups by where it was logged")
	}
	if Group(withStack("Payment slow", "refund")).Hash == a.Hash {
		t.Error("messages logged elsewhere should not group together")
	}
	if a.Title != "Payment slow: 3s" || a.Culprit != "shop.pay in charge" || a.Type != TypeMessage {
		t.Errorf("result = %+v", a)
	}
	// Only library frames: the message decides.
	lib := &event.Event{Message: "x 1", Stacktrace: &event.Stacktrace{Frames: []event.Frame{frame("lib", "f", 1, false)}}}
	if Group(lib).Hash != Group(&event.Event{Message: "x 2"}).Hash {
		t.Error("library-only stacks should fall back to the message")
	}
}

func TestGroupSyntheticExceptions(t *testing.T) {
	synthetic := func(msg, fn string) *event.Event {
		return &event.Event{Message: msg, Exceptions: []event.Exception{{
			Value:      msg,
			Mechanism:  &event.Mechanism{Synthetic: true},
			Stacktrace: &event.Stacktrace{Frames: []event.Frame{frame("shop.pay", fn, 1, true)}},
		}}}
	}
	a, b := Group(synthetic("Slow 3", "charge")), Group(synthetic("Slow 4", "charge"))
	if a.Hash != b.Hash || a.Type != TypeMessage || a.Title != "Slow 3" {
		t.Errorf("synthetic: %+v / %+v", a, b)
	}
	if strings.Contains(strings.Join(a.Components, "|"), "type:") {
		t.Errorf("a synthetic exception's type is made up and must not group: %q", a.Components)
	}
}

func TestGroupFingerprint(t *testing.T) {
	field := func(f event.FingerprintField) event.FingerprintPart { return event.FingerprintPart{Field: f} }
	e := func(fp ...event.FingerprintPart) *event.Event {
		ev := exceptionEvent("DBError", "timeout", frame("shop.db", "query", 1, true))
		ev.Transaction, ev.Fingerprint, ev.Level = "/checkout", fp, event.LevelError
		return ev
	}
	def := Group(e())
	custom := Group(e(event.Values("database-down")...))
	if custom.Hash == def.Hash || Group(e(event.Values("database-down")...)).Hash != custom.Hash ||
		Group(e(event.Values("other")...)).Hash == custom.Hash {
		t.Error("a fingerprint replaces the default grouping")
	}
	withDefault := Group(e(field(event.FingerprintDefault), event.FingerprintPart{Value: "eu"}))
	if withDefault.Hash == def.Hash || withDefault.Hash == custom.Hash {
		t.Error("{{ default }} plus a value splits the default issue")
	}
	if strings.Join(withDefault.Components, "|") != "fingerprint|"+strings.Join(def.Components, "|")+"|value:eu" {
		t.Errorf("components = %q", withDefault.Components)
	}
	byTransaction := Group(e(field(event.FingerprintTransaction), field(event.FingerprintExceptionType),
		field(event.FingerprintLevel), event.FingerprintPart{Value: "db"}))
	if strings.Join(byTransaction.Components, "|") != "fingerprint|transaction:/checkout|type:DBError|level:error|value:db" {
		t.Errorf("components = %q", byTransaction.Components)
	}
	// The fingerprint changes grouping, not naming.
	if custom.Title != def.Title || custom.Culprit != def.Culprit {
		t.Errorf("title %q culprit %q", custom.Title, custom.Culprit)
	}
}

func TestGroupFallback(t *testing.T) {
	a := Group(&event.Event{})
	if a.Title != "<unlabeled event>" || strings.Join(a.Components, "|") != "fallback" || a.Hash != Group(&event.Event{Level: event.LevelInfo}).Hash {
		t.Errorf("fallback = %+v", a)
	}
	if Group(&event.Event{Exceptions: []event.Exception{{Value: "only a value"}}}).Title != "only a value" {
		t.Error("an exception without type is named by its value")
	}
}

func TestGroupTransactionCulprit(t *testing.T) {
	if got := Group(&event.Event{Message: "x", Transaction: "POST /orders"}).Culprit; got != "POST /orders" {
		t.Errorf("culprit = %q", got)
	}
}
