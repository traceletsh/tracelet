package logs

import (
	"reflect"
	"testing"
)

func TestParseQuery(t *testing.T) {
	for in, want := range map[string]Query{
		"":                     {},
		"timeout":              {Words: []string{"timeout"}},
		`card  "was declined"`: {Words: []string{"card", "was declined"}},
		"order_id:42 failed":   {Words: []string{"failed"}, Terms: []Term{{"order_id", "42"}}},
		`plan:"pro max" x`:     {Words: []string{"x"}, Terms: []Term{{"plan", "pro max"}}},
		`"a:b"`:                {Words: []string{"a:b"}},
		"note: :x http://h":    {Words: []string{"note:", ":x"}, Terms: []Term{{"http", "//h"}}},
		`empty:""`:             {Terms: []Term{{"empty", ""}}},
	} {
		if got := ParseQuery(in); !reflect.DeepEqual(got, want) {
			t.Errorf("ParseQuery(%q) = %#v, want %#v", in, got, want)
		}
	}
}
