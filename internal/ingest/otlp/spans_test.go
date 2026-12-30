package otlp

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
)

func str(s string) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: s}}
}

func array(vs ...*commonpb.AnyValue) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{Values: vs}}}
}

func kvlist(kvs ...*commonpb.KeyValue) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{Values: kvs}}}
}

func kv(k string, v *commonpb.AnyValue) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: v}
}

func nested(depth int) *commonpb.AnyValue {
	v := str("leaf")
	for range depth {
		v = array(v)
	}
	return v
}

func TestValue(t *testing.T) {
	many := make([]*commonpb.AnyValue, maxArrayValues+5)
	for i := range many {
		many[i] = &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(i)}}
	}
	tests := []struct {
		name string
		in   *commonpb.AnyValue
		want any
		ok   bool
	}{
		{"string", str("checkout"), "checkout", true},
		{"string clipped", str(strings.Repeat("a", 20)), strings.Repeat("a", 10), true},
		{"bool", &commonpb.AnyValue{Value: &commonpb.AnyValue_BoolValue{BoolValue: true}}, true, true},
		{"int", &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: -7}}, int64(-7), true},
		{"double", &commonpb.AnyValue{Value: &commonpb.AnyValue_DoubleValue{DoubleValue: 0.5}}, 0.5, true},
		{"bytes", &commonpb.AnyValue{Value: &commonpb.AnyValue_BytesValue{BytesValue: []byte{0xde, 0xad}}}, "3q0=", true},
		{"empty", &commonpb.AnyValue{}, nil, false},
		{"nil", nil, nil, false},
		{"array skips unset values", array(str("a"), &commonpb.AnyValue{}, str("b")), []any{"a", "b"}, true},
		{"kvlist drops empty keys", kvlist(kv("a", str("x")), kv("", str("y")), kv("b", &commonpb.AnyValue{})), map[string]any{"a": "x"}, true},
		{"nesting at the limit", nested(maxMapDepth), []any{[]any{[]any{[]any{"leaf"}}}}, true},
		{"nesting past the limit", nested(maxMapDepth + 1), []any{[]any{[]any{[]any{}}}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := value(tt.in, 10, 0)
			if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("value = %#v, %v; want %#v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
	if got, _ := value(array(many...), 10, 0); len(got.([]any)) != maxArrayValues {
		t.Errorf("array kept %d values", len(got.([]any)))
	}
}

func TestAttributesLimits(t *testing.T) {
	kvs := []*commonpb.KeyValue{kv("", str("no key")), kv(strings.Repeat("k", maxKeyLength+1), str("long key"))}
	for i := range maxAttributes + 10 {
		kvs = append(kvs, kv(fmt.Sprint("a", i), str("v")))
	}
	got := attributes(kvs, 100)
	if len(got) != maxAttributes || got[strings.Repeat("k", maxKeyLength)] != "long key" || got[""] != nil {
		t.Errorf("kept %d attributes", len(got))
	}
}

func TestClip(t *testing.T) {
	tests := []struct {
		in    string
		limit int
		want  string
	}{
		{"short", 10, "short"},
		{"héllo", 2, "h"},
		{"héllo", 3, "hé"},
		{"日本語", 4, "日"},
		{"a\x00b", 10, "ab"},
		{"a\xffb", 10, "ab"},
		{"日本", 0, ""},
	}
	for _, tt := range tests {
		if got := clip(tt.in, tt.limit); got != tt.want {
			t.Errorf("clip(%q, %d) = %q, want %q", tt.in, tt.limit, got, tt.want)
		}
	}
}
