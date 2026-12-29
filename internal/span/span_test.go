package span

import "testing"

func TestIDs(t *testing.T) {
	for in, want := range map[string]string{
		"3c4c70b720d74131bda3bebf9a5a3cd2":     "3c4c70b720d74131bda3bebf9a5a3cd2",
		"3C4C70B7-20D7-4131-BDA3-BEBF9A5A3CD2": "3c4c70b720d74131bda3bebf9a5a3cd2",
		"00000000000000000000000000000000":     "",
		"3c4c70b720d74131bda3bebf9a5a3cd":      "",
		"zc4c70b720d74131bda3bebf9a5a3cd2":     "",
		"":                                     "",
	} {
		if got, ok := TraceID(in); got != want || ok != (want != "") {
			t.Errorf("TraceID(%q) = %q, %v", in, got, ok)
		}
	}
	for in, want := range map[string]string{
		"BF0C9EFA8DD36E46":                 "bf0c9efa8dd36e46",
		"0000000000000000":                 "",
		"bf0c9efa8dd36e4":                  "",
		"bf0c9efa-8dd36e4":                 "",
		"3c4c70b720d74131bda3bebf9a5a3cd2": "",
	} {
		if got, ok := SpanID(in); got != want || ok != (want != "") {
			t.Errorf("SpanID(%q) = %q, %v", in, got, ok)
		}
	}
	if !KindServer.Valid() || Kind("server ").Valid() || Kind("").Valid() {
		t.Error("Kind.Valid")
	}
}
