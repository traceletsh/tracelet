package event

import "encoding/json"

// FingerprintField names what part of an event a fingerprint part groups by.
type FingerprintField string

const (
	// FingerprintValue is a literal value the client chose.
	FingerprintValue FingerprintField = ""
	// FingerprintDefault stands for the default grouping, so a client can split an issue
	// further without replacing it.
	FingerprintDefault        FingerprintField = "default"
	FingerprintTransaction    FingerprintField = "transaction"
	FingerprintExceptionType  FingerprintField = "exception.type"
	FingerprintExceptionValue FingerprintField = "exception.value"
	FingerprintMessage        FingerprintField = "message"
	FingerprintLevel          FingerprintField = "level"
	FingerprintLogger         FingerprintField = "logger"
)

type FingerprintPart struct {
	Field FingerprintField `json:"field,omitempty"`
	Value string           `json:"value,omitempty"`
}

// Values is a fingerprint of literal values.
func Values(values ...string) []FingerprintPart {
	out := make([]FingerprintPart, len(values))
	for i, v := range values {
		out[i] = FingerprintPart{Value: v}
	}
	return out
}

// UnmarshalJSON also reads the plain strings events were queued and stored with before parts
// had fields; those were literal values.
func (p *FingerprintPart) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*p = FingerprintPart{Value: s}
		return nil
	}
	type plain FingerprintPart
	return json.Unmarshal(b, (*plain)(p))
}
