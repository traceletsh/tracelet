package logs

import (
	"testing"
	"time"
)

func TestLevels(t *testing.T) {
	for _, c := range []struct {
		severity int
		want     Level
	}{
		{1, LevelTrace}, {5, LevelDebug}, {9, LevelInfo}, {12, LevelInfo}, {13, LevelWarn},
		{17, LevelError}, {21, LevelFatal}, {24, LevelFatal}, {0, LevelInfo}, {25, LevelInfo},
	} {
		if got := LevelOf(c.severity); got != c.want {
			t.Errorf("LevelOf(%d) = %s, want %s", c.severity, got, c.want)
		}
	}
	for _, l := range Levels {
		if LevelOf(l.Severity()) != l {
			t.Errorf("%s does not round-trip", l)
		}
	}
	if Level("nope").Severity() != 0 {
		t.Error("unknown level has a severity")
	}
	for name, want := range map[string]Level{"WARNING": LevelWarn, "critical": LevelFatal, "log": LevelInfo} {
		if got, ok := ParseLevel(name); !ok || got != want {
			t.Errorf("ParseLevel(%q) = %s, %v", name, got, ok)
		}
	}
	if _, ok := ParseLevel("loud"); ok {
		t.Error("ParseLevel accepted an unknown level")
	}
}

func TestPatternOf(t *testing.T) {
	for body, want := range map[string]string{
		"Order 42 placed for 19.5":                              "Order {} placed for {}",
		"user 6f1e2c4a-9b7d-4c3e-8f2a-1b2c3d4e5f60 logged in":   "user {} logged in",
		"cache miss for key 9f86d081884c7d65  in   region eu-1": "cache miss for key {} in region eu-{}",
		"Queue full":        "Queue full",
		"retry a1 after 3s": "retry a1 after {}s",
		"v1.2.3 deployed":   "v{} deployed",
	} {
		if got := PatternOf(body); got != want {
			t.Errorf("PatternOf(%q) = %q, want %q", body, got, want)
		}
	}
	long := ""
	for range 300 {
		long += "é"
	}
	if p := PatternOf(long); len(p) > MaxPatternLength || p != long[:MaxPatternLength] {
		t.Errorf("long pattern cut to %d bytes", len(p))
	}
}

func TestTimeOf(t *testing.T) {
	received := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct{ t, want time.Time }{
		{received.Add(-time.Hour), received.Add(-time.Hour)},
		{received.Add(59 * time.Minute), received.Add(59 * time.Minute)},
		{received.Add(time.Hour), received},
		{time.Time{}, received},
	} {
		if got := TimeOf(c.t, received); !got.Equal(c.want) {
			t.Errorf("TimeOf(%v) = %v", c.t, got)
		}
	}
}

func TestKeepAttributes(t *testing.T) {
	attrs := map[string]any{"c": 3, "a": 1, "b": 2}
	Limits{MaxAttributes: 2}.KeepAttributes(attrs)
	if len(attrs) != 2 || attrs["a"] != 1 || attrs["b"] != 2 {
		t.Errorf("kept %v", attrs)
	}
	Limits{}.KeepAttributes(attrs)
	if len(attrs) != 2 {
		t.Errorf("no limit kept %v", attrs)
	}
}
