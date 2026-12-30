package webui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Handler serves the single-page app from fsys. Other paths fall back to index.html so
// client-side routes survive a reload; missing assets and anything under /api/ return 404
// instead, so API clients never receive HTML. A nil fsys serves a placeholder page.
func Handler(fsys fs.FS) http.Handler {
	if fsys == nil {
		return http.HandlerFunc(servePlaceholder)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "api" || strings.HasPrefix(name, "api/") {
			http.NotFound(w, r)
			return
		}
		if name == "" {
			name = "index.html"
		}
		if !fs.ValidPath(name) {
			http.NotFound(w, r)
			return
		}

		if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
			serveFile(w, r, fsys, name)
			return
		}
		// Files live under assets/ or at the top; deeper paths are routes, which may hold a
		// dot, as release versions do.
		if path.Ext(name) != "" && (strings.HasPrefix(name, "assets/") || !strings.Contains(name, "/")) {
			http.NotFound(w, r)
			return
		}
		serveFile(w, r, fsys, "index.html")
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) {
	// Vite content-hashes everything under assets/, so it can be cached forever;
	// index.html must always be revalidated to pick up new asset names after a deploy.
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFileFS(w, r, fsys, name) //nolint:gosec // name is checked with fs.ValidPath, and fs.FS cannot escape its root
}

const placeholder = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Tracelet</title></head>
<body style="font-family: system-ui, sans-serif; max-width: 40rem; margin: 4rem auto; padding: 0 1rem">
<h1>Tracelet is running</h1>
<p>This binary was built without the web UI. Build it with <code>make build</code>,
or run <code>make dev</code> for development.</p>
</body>
</html>
`

func servePlaceholder(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(placeholder))
}
