package ingest

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/andybalholm/brotli"
)

// Errors ReadBody returns for bodies it refuses, so protocols can answer them in their own terms.
var (
	ErrTooLarge            = errors.New("request body too large")
	ErrUnsupportedEncoding = errors.New("unsupported content encoding")
)

// ReadBody reads and decompresses the request body. Both sizes are capped, so a small compressed
// body cannot expand into an unbounded amount of memory.
func ReadBody(r *http.Request, maxCompressed, maxDecompressed int64) ([]byte, error) {
	if r.ContentLength > maxCompressed {
		return nil, ErrTooLarge
	}
	raw, err := readAtMost(r.Body, maxCompressed)
	if err != nil {
		return nil, err
	}

	var dec io.Reader
	switch enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding"))); enc {
	case "", "identity":
		if int64(len(raw)) > maxDecompressed {
			return nil, ErrTooLarge
		}
		return raw, nil
	case "gzip", "x-gzip":
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("gzip: %w", err)
		}
		dec = gz
	case "deflate":
		// HTTP deflate means zlib, but some clients send raw deflate.
		if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
			dec = zr
		} else {
			dec = flate.NewReader(bytes.NewReader(raw))
		}
	case "br":
		dec = brotli.NewReader(bytes.NewReader(raw))
	default:
		return nil, fmt.Errorf("%w %q", ErrUnsupportedEncoding, enc)
	}

	out, err := readAtMost(dec, maxDecompressed)
	if err != nil && !errors.Is(err, ErrTooLarge) {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	return out, err
}

func readAtMost(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrTooLarge
	}
	return b, nil
}
