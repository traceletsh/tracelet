package sentry

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Envelope is the format SDKs send to /envelope/: a JSON header line, then items, each a JSON
// header line followed by a payload. A payload is either length bytes long (when the item header
// has length) or runs to the end of the line.
// See https://develop.sentry.dev/sdk/data-model/envelopes/.
type Envelope struct {
	Header EnvelopeHeader
	Items  []Item
}

type EnvelopeHeader struct {
	EventID string `json:"event_id"`
	DSN     string `json:"dsn"`
}

type Item struct {
	Type    string
	Payload []byte
}

// MalformedError says why an envelope could not be parsed.
type MalformedError struct{ Reason string }

func (e *MalformedError) Error() string { return "malformed envelope: " + e.Reason }

func malformed(format string, args ...any) error {
	return &MalformedError{Reason: fmt.Sprintf(format, args...)}
}

func ParseEnvelope(body []byte) (*Envelope, error) {
	line, rest := nextLine(body)
	if !isObject(line) {
		return nil, malformed("header is not a JSON object")
	}
	env := &Envelope{}
	if err := json.Unmarshal(line, &env.Header); err != nil {
		return nil, malformed("header: %v", err)
	}

	for len(rest) > 0 {
		line, rest = nextLine(rest)
		// Tolerate blank lines between items and after the last one.
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var h struct {
			Type   string `json:"type"`
			Length *int   `json:"length"`
		}
		if !isObject(line) {
			return nil, malformed("item %d header is not a JSON object", len(env.Items))
		}
		if err := json.Unmarshal(line, &h); err != nil {
			return nil, malformed("item %d header: %v", len(env.Items), err)
		}
		if h.Type == "" {
			return nil, malformed("item %d has no type", len(env.Items))
		}

		var payload []byte
		if h.Length != nil {
			n := *h.Length
			if n < 0 || n > len(rest) {
				return nil, malformed("item %d length %d exceeds the %d bytes left", len(env.Items), n, len(rest))
			}
			payload, rest = rest[:n], rest[n:]
			switch {
			case len(rest) == 0:
			case rest[0] == '\n':
				rest = rest[1:]
			case bytes.HasPrefix(rest, []byte("\r\n")):
				rest = rest[2:]
			default:
				return nil, malformed("item %d is longer than its length %d", len(env.Items), n)
			}
		} else {
			payload, rest = nextLine(rest)
		}
		env.Items = append(env.Items, Item{Type: h.Type, Payload: payload})
	}
	return env, nil
}

func nextLine(b []byte) (line, rest []byte) {
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		return bytes.TrimSuffix(b, []byte("\r")), nil
	}
	return bytes.TrimSuffix(b[:i], []byte("\r")), b[i+1:]
}

func isObject(b []byte) bool {
	b = bytes.TrimSpace(b)
	return len(b) >= 2 && b[0] == '{' && b[len(b)-1] == '}' && json.Valid(b)
}
