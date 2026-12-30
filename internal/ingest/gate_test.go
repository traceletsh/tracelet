package ingest

import (
	"testing"
)

func TestGate(t *testing.T) {
	g := NewGate(1, 0)
	release, ok := g.Enter(t.Context())
	if !ok {
		t.Fatal("first request waited")
	}
	if _, ok := g.Enter(t.Context()); ok {
		t.Fatal("entered a full gate")
	}
	release()
	if _, ok := g.Enter(t.Context()); !ok {
		t.Fatal("slot was not given back")
	}
	var open *Gate
	if _, ok := open.Enter(t.Context()); !ok {
		t.Fatal("a nil gate refused")
	}
	if _, ok := open.EnterTelemetry(t.Context()); !ok {
		t.Fatal("a nil gate refused telemetry")
	}
}

func TestGateReservesErrors(t *testing.T) {
	g := NewGate(3, 1)
	for range 2 {
		if _, ok := g.EnterTelemetry(t.Context()); !ok {
			t.Fatal("telemetry refused below its share")
		}
	}
	if _, ok := g.TryTelemetry(); ok {
		t.Fatal("telemetry took a reserved slot")
	}
	release, ok := g.Enter(t.Context())
	if !ok {
		t.Fatal("an error request found no slot")
	}
	release()
}
