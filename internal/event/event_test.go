package event

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestEncodeDecode(t *testing.T) {
	yes := true
	e := &Event{
		EventID:    "fc6d8c0c43fc4630ad850ee518f1b9d0",
		ProjectID:  7,
		Timestamp:  time.Date(2026, 12, 18, 12, 0, 0, 123e6, time.UTC),
		Level:      LevelError,
		Message:    strings.Repeat("compressible ", 200),
		Exceptions: []Exception{{Type: "E", Stacktrace: &Stacktrace{Frames: []Frame{{Function: "f", InApp: &yes}}}}},
		User:       &User{ID: "42"},
		Contexts:   map[string]any{"os": map[string]any{"name": "linux"}},
	}
	b, err := Encode(e)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > len(e.Message)/4 {
		t.Errorf("encoded %d bytes for a %d byte message; expected compression", len(b), len(e.Message))
	}
	back, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if back.EventID != e.EventID || !back.Timestamp.Equal(e.Timestamp) || back.Message != e.Message || back.User.ID != "42" ||
		!back.Exceptions[0].Stacktrace.Frames[0].IsInApp() || back.Contexts["os"].(map[string]any)["name"] != "linux" {
		t.Errorf("round trip = %+v", back)
	}
	for _, bad := range [][]byte{nil, []byte("not zstd"), bytes.Repeat([]byte{0x28, 0xb5, 0x2f, 0xfd}, 2)} {
		if _, err := Decode(bad); err == nil {
			t.Errorf("Decode(%q) accepted", bad)
		}
	}
}

func TestUserKey(t *testing.T) {
	for _, tc := range []struct {
		user *User
		want string
	}{
		{nil, ""},
		{&User{}, ""},
		{&User{Name: "Jane"}, ""},
		{&User{ID: "1", Email: "a@b.c", Username: "jane", IPAddress: "10.0.0.1"}, "id:1"},
		{&User{Email: "a@b.c", Username: "jane", IPAddress: "10.0.0.1"}, "email:a@b.c"},
		{&User{Username: "jane", IPAddress: "10.0.0.1"}, "username:jane"},
		{&User{IPAddress: "10.0.0.1"}, "ip:10.0.0.1"},
	} {
		if got := tc.user.Key(); got != tc.want {
			t.Errorf("%+v: Key() = %q, want %q", tc.user, got, tc.want)
		}
	}
	if (Frame{}).IsInApp() {
		t.Error("an unclassified frame counts as library code")
	}
}
