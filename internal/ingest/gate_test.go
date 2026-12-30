package ingest

import (
	"testing"
)

func TestGate(t *testing.T) {
	g := NewGate(1)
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
}
