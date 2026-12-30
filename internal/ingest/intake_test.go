package ingest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/store"
)

func TestRetryAfterSeconds(t *testing.T) {
	for d, want := range map[time.Duration]int64{0: 1, time.Millisecond: 1, time.Second: 1, 1500 * time.Millisecond: 2, time.Minute: 60} {
		if got := (&Error{RetryAfter: d}).RetryAfterSeconds(); got != want {
			t.Errorf("RetryAfterSeconds(%v) = %d, want %d", d, got, want)
		}
	}
}

type keyMap map[string]store.IngestKey

func (m keyMap) Get(_ context.Context, publicKey string) (store.IngestKey, bool, error) {
	k, ok := m[publicKey]
	return k, ok, nil
}

func TestAuthorize(t *testing.T) {
	keys := keyMap{"live": {ID: 1, Active: true}, "off": {ID: 2}}
	for key, want := range map[string]Reason{
		"":                                   Unauthenticated,
		"nope":                               Forbidden,
		"off":                                Forbidden,
		string(make([]byte, maxKeyLength+1)): Forbidden,
	} {
		_, err := Authorize(t.Context(), keys, key)
		if e, ok := errors.AsType[*Error](err); !ok || e.Reason != want {
			t.Errorf("Authorize(%q) = %v, want reason %d", key, err, want)
		}
	}
	if k, err := Authorize(t.Context(), keys, "live"); err != nil || k.ID != 1 {
		t.Errorf("live key = %+v, %v", k, err)
	}
}

func TestWrite(t *testing.T) {
	for werr, want := range map[error]Reason{queue.ErrFull: Busy, queue.ErrClosed: ShuttingDown} {
		err := Write(t.Context(), func(context.Context, []int) error { return werr }, []int{1})
		if e, ok := errors.AsType[*Error](err); !ok || e.Reason != want || e.RetryAfter == 0 {
			t.Errorf("writer failing with %v: %v", werr, err)
		}
	}
	called := false
	if err := Write(t.Context(), func(context.Context, []int) error { called = true; return nil }, nil); err != nil || called {
		t.Errorf("nothing to write: called %v, %v", called, err)
	}
}
