package ingest

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
)

func compress(t *testing.T, encoding string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w io.WriteCloser
	switch encoding {
	case "gzip":
		w = gzip.NewWriter(&buf)
	case "zlib":
		w = zlib.NewWriter(&buf)
	case "flate":
		w, _ = flate.NewWriter(&buf, flate.DefaultCompression)
	case "br":
		w = brotli.NewWriter(&buf)
	default:
		t.Fatalf("unknown encoding %q", encoding)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func bodyRequest(body []byte, encoding string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/1/envelope/", bytes.NewReader(body))
	if encoding != "" {
		r.Header.Set("Content-Encoding", encoding)
	}
	return r
}

func TestReadBody(t *testing.T) {
	data := []byte(strings.Repeat(`{"message":"hello"}`, 100))
	tests := map[string]struct {
		header string
		body   []byte
	}{
		"identity":      {"", data},
		"identity name": {"identity", data},
		"gzip":          {"gzip", compress(t, "gzip", data)},
		"x-gzip":        {"x-gzip", compress(t, "gzip", data)},
		"gzip any case": {" GZip ", compress(t, "gzip", data)},
		"deflate zlib":  {"deflate", compress(t, "zlib", data)},
		"deflate raw":   {"deflate", compress(t, "flate", data)},
		"brotli":        {"br", compress(t, "br", data)},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ReadBody(bodyRequest(tc.body, tc.header), 1<<20, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, data) {
				t.Errorf("body = %.40q…, want the original", got)
			}
		})
	}
}

func TestReadBodyLimits(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 1000)
	zipped := compress(t, "gzip", data)

	tests := map[string]struct {
		r                  *http.Request
		maxComp, maxDecomp int64
		wantErr            error
	}{
		"exactly at both limits":     {bodyRequest(data, ""), 1000, 1000, nil},
		"over compressed limit":      {bodyRequest(data, ""), 999, 5000, ErrTooLarge},
		"plain over decompressed":    {bodyRequest(data, ""), 5000, 999, ErrTooLarge},
		"gzip bomb":                  {bodyRequest(zipped, "gzip"), 5000, 999, ErrTooLarge},
		"gzip at decompressed limit": {bodyRequest(zipped, "gzip"), 5000, 1000, nil},
		"unsupported encoding":       {bodyRequest(data, "zstd"), 5000, 5000, ErrUnsupportedEncoding},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ReadBody(tc.r, tc.maxComp, tc.maxDecomp)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}

	t.Run("declared length over limit", func(t *testing.T) {
		r := bodyRequest(data, "")
		r.ContentLength = 1 << 30
		if _, err := ReadBody(r, 5000, 5000); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestReadBodyCorrupt(t *testing.T) {
	zipped := compress(t, "gzip", []byte("hello world"))
	for name, r := range map[string]*http.Request{
		"not gzip":    bodyRequest([]byte("plain text"), "gzip"),
		"truncated":   bodyRequest(zipped[:len(zipped)-6], "gzip"),
		"not brotli":  bodyRequest([]byte("plain text"), "br"),
		"not deflate": bodyRequest([]byte{0xff, 0xff, 0xff}, "deflate"),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadBody(r, 1<<20, 1<<20)
			if err == nil || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrUnsupportedEncoding) {
				t.Fatalf("err = %v, want a read error", err)
			}
		})
	}
}
