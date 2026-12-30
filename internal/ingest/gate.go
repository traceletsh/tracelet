package ingest

import (
	"context"
	"time"
)

// gateWait is how long a request waits for a slot before the client is told to come back.
const gateWait = time.Second

// Gate bounds the ingest requests handled at once, whatever the protocol. Each may hold a body of
// the decompressed size limit, so this is what bounds their memory. A nil Gate lets every request
// in.
type Gate struct {
	slots chan struct{}
}

func NewGate(n int) *Gate {
	return &Gate{slots: make(chan struct{}, max(n, 1))}
}

// Enter takes a slot, waiting a moment for one. It reports false when the server stays busy, and
// otherwise returns the function that gives the slot back.
func (g *Gate) Enter(ctx context.Context) (release func(), ok bool) {
	if g == nil {
		return func() {}, true
	}
	t := time.NewTimer(gateWait)
	defer t.Stop()
	select {
	case g.slots <- struct{}{}:
		return func() { <-g.slots }, true
	case <-t.C:
		return nil, false
	case <-ctx.Done():
		return nil, false
	}
}
