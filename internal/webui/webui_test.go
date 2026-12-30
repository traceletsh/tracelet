package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

var testFS = fstest.MapFS{
	"index.html":         {Data: []byte("<html>app</html>")},
	"favicon.svg":        {Data: []byte("<svg/>")},
	"assets/index-a1.js": {Data: []byte("console.log(1)")},
}

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestHandler(t *testing.T) {
	h := Handler(testFS)

	tests := []struct {
		target    string
		status    int
		body      string
		cacheCtrl string
	}{
		{"/", http.StatusOK, "<html>app</html>", "no-cache"},
		{"/issues/42", http.StatusOK, "<html>app</html>", "no-cache"},
		{"/favicon.svg", http.StatusOK, "<svg/>", "no-cache"},
		{"/assets/index-a1.js", http.StatusOK, "console.log(1)", "public, max-age=31536000, immutable"},
		{"/assets/missing.js", http.StatusNotFound, "", ""},
		{"/missing.png", http.StatusNotFound, "", ""},
		{"/o/acme/releases/web/web@1.2.0", http.StatusOK, "<html>app</html>", "no-cache"},
		{"/api/v1/unknown", http.StatusNotFound, "", ""},
		{"/api", http.StatusNotFound, "", ""},
		{"/assets", http.StatusOK, "<html>app</html>", "no-cache"},
	}
	for _, tc := range tests {
		t.Run(tc.target, func(t *testing.T) {
			rec := get(t, h, tc.target)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if tc.body != "" && rec.Body.String() != tc.body {
				t.Errorf("body = %q, want %q", rec.Body.String(), tc.body)
			}
			if got := rec.Header().Get("Cache-Control"); got != tc.cacheCtrl {
				t.Errorf("Cache-Control = %q, want %q", got, tc.cacheCtrl)
			}
		})
	}
}

func TestHandlerPlaceholder(t *testing.T) {
	h := Handler(nil)

	rec := get(t, h, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "built without the web UI") {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body.String())
	}
	if rec := get(t, h, "/issues"); rec.Code != http.StatusNotFound {
		t.Fatalf("non-root status = %d, want 404", rec.Code)
	}
}
