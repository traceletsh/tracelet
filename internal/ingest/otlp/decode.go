package otlp

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// encoding is how a request's body, and so its answer, is written.
type encoding int

const (
	encodingProtobuf encoding = iota
	encodingJSON
)

var errUnsupportedType = errors.New("unsupported content type")

func encodingOf(contentType string) (encoding, error) {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil && contentType != "" {
		return 0, errUnsupportedType
	}
	switch mt {
	case "application/x-protobuf", "application/protobuf":
		return encodingProtobuf, nil
	case "application/json":
		return encodingJSON, nil
	}
	return 0, errUnsupportedType
}

// decode reads an export request in either encoding.
func decode(body []byte, enc encoding, m proto.Message) error {
	if enc == encodingProtobuf {
		return proto.Unmarshal(body, m)
	}
	fixed, err := hexIDsToBase64(body)
	if err != nil {
		return err
	}
	return protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(fixed, m)
}

// idFields are the fields OTLP's JSON writes as hex, where protobuf's JSON mapping expects
// base64.
var idFields = map[string]bool{
	"traceId": true, "spanId": true, "parentSpanId": true,
	"trace_id": true, "span_id": true, "parent_span_id": true,
}

func hexIDsToBase64(body []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	rewriteIDs(v)
	return json.Marshal(v)
}

func rewriteIDs(v any) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			if s, ok := x.(string); ok && idFields[k] {
				if b, err := hex.DecodeString(strings.TrimSpace(s)); err == nil {
					v[k] = base64.StdEncoding.EncodeToString(b)
				}
				continue
			}
			rewriteIDs(x)
		}
	case []any:
		for _, x := range v {
			rewriteIDs(x)
		}
	}
}
