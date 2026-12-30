package ingest

import (
	"context"
	"time"
)

const gateWait = time.Second

// Gate bounds the ingest requests handled at once, whatever the protocol. Each may hold a body of
// the decompressed size limit, so this is what bounds their memory. Spans and logs may only take
// some of the slots, so requests with errors always find one. A nil Gate lets every request in.
type Gate struct {
	slots     chan struct{}
	telemetry chan struct{}
}

// NewGate lets n requests in at once, reserved of them for requests with errors.
func NewGate(n, reserved int) *Gate {
	n = max(n, 1)
	return &Gate{slots: make(chan struct{}, n), telemetry: make(chan struct{}, max(n-reserved, 1))}
}

// Enter takes a slot, waiting a moment for one. It reports false when the server stays busy, and
// otherwise returns the function that gives the slot back.
func (g *Gate) Enter(ctx context.Context) (release func(), ok bool) {
	if g == nil {
		return func() {}, true
	}
	return take(ctx, g.slots)
}

// EnterTelemetry takes a slot for a request that only carries spans or logs, which it waits a
// moment for before it waits for a slot as Enter does.
func (g *Gate) EnterTelemetry(ctx context.Context) (release func(), ok bool) {
	if g == nil {
		return func() {}, true
	}
	releaseTelemetry, ok := take(ctx, g.telemetry)
	if !ok {
		return nil, false
	}
	releaseSlot, ok := take(ctx, g.slots)
	if !ok {
		releaseTelemetry()
		return nil, false
	}
	return func() { releaseSlot(); releaseTelemetry() }, true
}

// TryTelemetry lets a request that entered write its spans or logs, if few enough others are.
// It does not wait: the request holds a slot that errors may need.
func (g *Gate) TryTelemetry() (release func(), ok bool) {
	if g == nil {
		return func() {}, true
	}
	select {
	case g.telemetry <- struct{}{}:
		return func() { <-g.telemetry }, true
	default:
		return nil, false
	}
}

func take(ctx context.Context, slots chan struct{}) (release func(), ok bool) {
	t := time.NewTimer(gateWait)
	defer t.Stop()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, true
	case <-t.C:
		return nil, false
	case <-ctx.Done():
		return nil, false
	}
}
