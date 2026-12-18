// Command capture-fixtures records what Sentry SDKs send, as test fixtures for the ingest code.
// It answers every request like Sentry would and writes each one as <out>/<prefix>-<n>.json
// (method, path, query, headers) and <prefix>-<n>.body (the body exactly as received).
//
// See run.sh for how the SDK scripts in this directory are pointed at it.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

type request struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   string            `json:"query,omitempty"`
	Headers map[string]string `json:"headers"`
}

// recorded keeps the headers ingest looks at; the rest (Host, lengths) depend on the capture.
var recorded = []string{"Content-Type", "Content-Encoding", "X-Sentry-Auth", "User-Agent"}

func main() {
	addr := flag.String("addr", "127.0.0.1:9123", "address to listen on")
	out := flag.String("out", "testdata/sentry", "directory to write fixtures to")
	prefix := flag.String("prefix", "capture", "fixture file name prefix")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o750); err != nil {
		log.Fatal(err)
	}
	var (
		mu sync.Mutex
		n  int
	)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		req := request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Headers: map[string]string{}}
		for _, h := range recorded {
			if v := r.Header.Get(h); v != "" {
				req.Headers[h] = v
			}
		}
		meta, _ := json.MarshalIndent(req, "", "  ")

		mu.Lock()
		n++
		name := filepath.Join(*out, fmt.Sprintf("%s-%d", *prefix, n))
		mu.Unlock()
		if err := os.WriteFile(name+".json", append(meta, '\n'), 0o600); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(name+".body", body, 0o600); err != nil {
			log.Fatal(err)
		}
		log.Printf("recorded %s", name)

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"00000000000000000000000000000000"}`)
	})
	log.Printf("listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil)) //nolint:gosec // local capture tool
}
