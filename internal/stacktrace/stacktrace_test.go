package stacktrace

import (
	"testing"

	"github.com/traceletsh/tracelet/internal/event"
)

// Stacks as OpenTelemetry SDKs recorded them, with paths made neutral.
const (
	pythonChained = `Traceback (most recent call last):
  File "/srv/shop/app.py", line 42, in checkout
    charge(order_id)
  File "/srv/shop/app.py", line 34, in charge
    raise ValueError(f"card declined for order {order_id}")
ValueError: card declined for order 1007

The above exception was the direct cause of the following exception:

Traceback (most recent call last):
  File "/srv/venv/lib/python3.12/site-packages/opentelemetry/trace/__init__.py", line 634, in use_span
    yield span
  File "/srv/venv/lib/python3.12/site-packages/flask/app.py", line 1511, in wsgi_app
    response = self.full_dispatch_request()
               ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
  File "/srv/shop/app.py", line 44, in checkout
    raise RuntimeError("checkout failed") from e
RuntimeError: checkout failed
`
	pythonKeyError = `Traceback (most recent call last):
  File "/srv/shop/app.py", line 51, in handled
    {}["sku"]
    ~~^^^^^^^
KeyError: 'sku'
`
	nodeStack = `PaymentError: card declined for order 1007
    at /srv/web/app.cjs:20:13
    at AsyncLocalStorage.run (node:internal/async_local_storage/async_hooks:91:14)
    at ContextAPI.with (/srv/web/node_modules/@opentelemetry/api/dist/api/context.cjs:46:40)
    at charge (/srv/web/app.cjs:18:17)
    at async Server.<anonymous> (file:///srv/web/server.mjs:35:5)
    at Server.emit (node:events:519:28)`
	javaStack = `java.lang.IllegalStateException: checkout failed
	at Shop.charge(Shop.java:29)
	at Shop.lambda$main$0(Shop.java:41)
	at jdk.httpserver/com.sun.net.httpserver.Filter$Chain.doFilter(Filter.java:95)
	at java.base/java.lang.Thread.run(Thread.java:840)
Caused by: Shop$PaymentException: card declined
for order 1007
	at Shop.charge(Shop.java:25)
	at org.springframework.web.servlet.FrameworkServlet.service(FrameworkServlet.java:883)
	... 3 more
	Suppressed: java.io.IOException: close failed
		at Shop.close(Shop.java:70)
`
	goStack = `goroutine 33 [running]:
go.opentelemetry.io/otel/sdk/trace.recordStackTrace(...)
	/home/dev/go/pkg/mod/go.opentelemetry.io/otel/sdk@v1.48.0/trace/span.go:527
go.opentelemetry.io/otel/sdk/trace.(*recordingSpan).RecordError(0x4e4ce1814780, {0x101a33e38, 0x4e4ce180e140}, {0x4e4ce180e150, 0x1, 0x1})
	/home/dev/go/pkg/mod/go.opentelemetry.io/otel/sdk@v1.48.0/trace/span.go:509 +0x358
main.charge({0x101a40518, 0x4e4ce1810360}, 0x3ef)
	/srv/worker/main.go:28 +0x240
main.main.func1({0x101a3f7f0, 0x4e4ce181e100}, 0x4e4ce182e140)
	/srv/worker/main.go:46 +0x4c
panic({0x101962948?, 0x101a9d6e0?})
	/usr/lib/go/src/runtime/panic.go:859 +0x120
net/http.(*ServeMux).ServeHTTP(0x101a40518?, {0x101a3f7f0, 0x4e4ce181e100}, 0x4e4ce182e140)
	/home/dev/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.0.linux-amd64/src/net/http/server.go:2903 +0x194
github.com/acme/shop/internal/pay.(*Client).Charge(...)
	/srv/worker/internal/pay/client.go:12
created by net/http.(*Server).Serve in goroutine 1
	/usr/lib/go/src/net/http/server.go:3454 +0x3d4
`
)

type frame struct {
	where, fn string
	line      int
	inApp     *bool
}

func frames(st *event.Stacktrace) []frame {
	if st == nil {
		return nil
	}
	out := []frame{}
	for _, f := range st.Frames {
		where := f.Filename
		if f.Module != "" {
			where = f.Module
		}
		out = append(out, frame{where, f.Function, f.Lineno, f.InApp})
	}
	return out
}

func TestPython(t *testing.T) {
	chain := Parse(Python, pythonChained)
	if len(chain) != 2 {
		t.Fatalf("chain = %+v", chain)
	}
	if x := chain[0]; x.Type != "ValueError" || x.Value != "card declined for order 1007" || len(x.Stacktrace.Frames) != 2 {
		t.Errorf("cause = %+v", x)
	}
	raised := chain[1]
	if raised.Type != "RuntimeError" || raised.Value != "checkout failed" {
		t.Errorf("raised = %+v", raised)
	}
	f := raised.Stacktrace.Frames
	if len(f) != 3 || f[0].Filename != "site-packages/opentelemetry/trace/__init__.py" || f[0].Function != "use_span" ||
		f[1].ContextLine != "response = self.full_dispatch_request()" || f[2].Filename != "shop/app.py" ||
		f[2].AbsPath != "/srv/shop/app.py" || f[2].Lineno != 44 || f[2].InApp != nil {
		t.Errorf("frames = %+v", f)
	}
	if x := Parse("", pythonKeyError); len(x) != 1 || x[0].Type != "KeyError" || x[0].Value != "'sku'" ||
		x[0].Stacktrace.Frames[0].ContextLine != `{}["sku"]` {
		t.Errorf("detected = %+v", x)
	}
}

func TestV8(t *testing.T) {
	chain := Parse(JavaScript, nodeStack)
	if len(chain) != 1 || chain[0].Type != "PaymentError" || chain[0].Value != "card declined for order 1007" {
		t.Fatalf("chain = %+v", chain)
	}
	f := chain[0].Stacktrace.Frames
	if len(f) != 6 {
		t.Fatalf("frames = %+v", f)
	}
	if f[0].Function != "Server.emit" || f[0].Filename != "node:events" || f[0].InApp == nil || *f[0].InApp {
		t.Errorf("oldest = %+v", f[0])
	}
	if f[1].Function != "Server.<anonymous>" || f[1].AbsPath != "/srv/web/server.mjs" || f[1].Colno != 5 {
		t.Errorf("async = %+v", f[1])
	}
	if f[3].Filename != "node_modules/@opentelemetry/api/dist/api/context.cjs" {
		t.Errorf("library = %+v", f[3])
	}
	if f[5].Function != "" || f[5].Filename != "web/app.cjs" || f[5].Lineno != 20 || f[5].InApp != nil {
		t.Errorf("newest = %+v", f[5])
	}
}

func TestJava(t *testing.T) {
	chain := Parse(Java, javaStack)
	if len(chain) != 2 {
		t.Fatalf("chain = %+v", chain)
	}
	cause, raised := chain[0], chain[1]
	if cause.Type != "Shop.PaymentException" || cause.Value != "card declined\nfor order 1007" {
		t.Errorf("cause = %+v", cause)
	}
	if raised.Type != "java.lang.IllegalStateException" || raised.Value != "checkout failed" {
		t.Errorf("raised = %+v", raised)
	}
	no, yes := false, true
	want := []frame{
		{"java.lang.Thread", "run", 840, &no},
		{"com.sun.net.httpserver.Filter$Chain", "doFilter", 95, &no},
		{"Shop", "lambda$main$0", 41, &yes},
		{"Shop", "charge", 29, &yes},
	}
	got := frames(raised.Stacktrace)
	if len(got) != len(want) {
		t.Fatalf("frames = %+v", got)
	}
	for i := range want {
		if got[i].where != want[i].where || got[i].fn != want[i].fn || got[i].line != want[i].line || *got[i].inApp != *want[i].inApp {
			t.Errorf("frame %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if f := cause.Stacktrace.Frames; len(f) != 2 || f[1].Filename != "Shop.java" || *f[0].InApp {
		t.Errorf("cause frames = %+v", f)
	}
}

func TestGo(t *testing.T) {
	chain := Parse(Go, goStack)
	if len(chain) != 1 || chain[0].Type != "" || chain[0].Value != "" {
		t.Fatalf("chain = %+v", chain)
	}
	no, yes := false, true
	want := []frame{
		{"net/http", "(*Server).Serve", 3454, &no},
		{"github.com/acme/shop/internal/pay", "(*Client).Charge", 12, &yes},
		{"net/http", "(*ServeMux).ServeHTTP", 2903, &no},
		{"runtime/panic.go", "panic", 859, &no},
		{"main", "main.func1", 46, &yes},
		{"main", "charge", 28, &yes},
	}
	got := frames(chain[0].Stacktrace)
	if len(got) != len(want) {
		t.Fatalf("frames = %+v", got)
	}
	for i := range want {
		w := want[i]
		if got[i].where != w.where || got[i].fn != w.fn || got[i].line != w.line || *got[i].inApp != *w.inApp {
			t.Errorf("frame %d = %+v, want %+v", i, got[i], w)
		}
	}
}

func TestUnknown(t *testing.T) {
	for _, text := range []string{"", "   ", "just a message", "Traceback (most recent call last):\n"} {
		if got := Parse("", text); got != nil {
			t.Errorf("%q: %+v", text, got)
		}
	}
	if got := Parse(LanguageOf("ruby"), "app.rb:3:in `boom': failed (RuntimeError)\n\tfrom app.rb:7"); got != nil {
		t.Errorf("a format without a parser: %+v", got)
	}
	if LanguageOf("nodejs") != JavaScript || LanguageOf("webjs") != JavaScript || LanguageOf("Go") != Go {
		t.Error("languages")
	}
}

func TestShortPath(t *testing.T) {
	for in, want := range map[string]string{
		"/srv/venv/lib/python3.12/site-packages/flask/app.py": "site-packages/flask/app.py",
		"/srv/web/node_modules/a/b.js":                        "node_modules/a/b.js",
		"/home/dev/go/pkg/mod/github.com/x/y@v1/z.go":         "pkg/mod/github.com/x/y@v1/z.go",
		"/srv/shop/views/orders.py":                           "views/orders.py",
		"app.py":                                              "app.py",
		"https://cdn.example.com/app.js":                      "https://cdn.example.com/app.js",
	} {
		if got := shortPath(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestJavaSuppressedCause(t *testing.T) {
	text := "java.lang.IllegalStateException: checkout failed\n" +
		"\tat Shop.charge(Shop.java:29)\n" +
		"\tSuppressed: java.io.IOException: close failed\n" +
		"\t\tat Shop.close(Shop.java:70)\n" +
		"\tCaused by: java.net.SocketException: reset\n" +
		"\t\tat Shop.flush(Shop.java:75)\n" +
		"Caused by: java.sql.SQLException: db down\n" +
		"\tat Shop.query(Shop.java:80)\n"
	chain := Parse(Java, text)
	if len(chain) != 2 || chain[0].Type != "java.sql.SQLException" || chain[1].Type != "java.lang.IllegalStateException" {
		t.Fatalf("chain = %+v", chain)
	}
	if f := chain[1].Stacktrace.Frames; len(f) != 1 || f[0].Function != "charge" {
		t.Errorf("raised frames = %+v", f)
	}
}

func TestPythonRecursion(t *testing.T) {
	text := "Traceback (most recent call last):\n" +
		"  File \"/srv/shop/app.py\", line 9, in walk\n" +
		"    return walk(n + 1)\n" +
		"  [Previous line repeated 996 more times]\n" +
		"  File \"/srv/shop/app.py\", line 8, in walk\n" +
		"    if n < 0:\n" +
		"RecursionError: maximum recursion depth exceeded in comparison\n"
	chain := Parse(Python, text)
	if len(chain) != 1 || chain[0].Type != "RecursionError" || chain[0].Value != "maximum recursion depth exceeded in comparison" ||
		len(chain[0].Stacktrace.Frames) != 2 {
		t.Errorf("chain = %+v", chain)
	}
}

func TestGoModuleWithoutDomain(t *testing.T) {
	for pkg, want := range map[string]bool{
		"shop/internal/pay": true, "main": true, "net/http": false, "runtime": false,
		"github.com/acme/shop": true, "encoding/json": false,
	} {
		if got := goInApp(pkg, "/srv/shop/x.go"); got != want {
			t.Errorf("%s: in app %v", pkg, got)
		}
	}
}
