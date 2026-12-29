package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

func TestAPITokens(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	expires := e.clock.now().Add(30 * 24 * time.Hour)
	tok, err := e.s.CreateAPIToken(ctx, e.org.ID, store.NewAPIToken{
		Name: "CI", Hash: "h1", LastCharacters: "abcd", Scopes: []string{store.ScopeCI},
		CreatedBy: e.owner.ID, ExpiresAt: &expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	if tok.OrgSlug != e.org.Slug || tok.CreatedBy == nil || tok.CreatedBy.ID != e.owner.ID || !tok.HasScope(store.ScopeCI) {
		t.Fatalf("created = %+v", tok)
	}
	if tok.Expired(e.clock.now()) || !tok.Expired(expires) {
		t.Fatal("expiry is off")
	}
	if _, err := e.s.CreateAPIToken(ctx, e.org.ID, store.NewAPIToken{Name: "dup", Hash: "h1", Scopes: []string{store.ScopeCI}, CreatedBy: e.owner.ID}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate hash = %v", err)
	}

	got, err := e.s.APITokenByHash(ctx, "h1")
	if err != nil || got.ID != tok.ID || got.LastUsedAt != nil {
		t.Fatalf("by hash = %+v, %v", got, err)
	}
	if err := e.s.TouchAPIToken(ctx, tok.ID, e.clock.now()); err != nil {
		t.Fatal(err)
	}
	list, err := e.s.APITokens(ctx, e.org.ID)
	if err != nil || len(list) != 1 || list[0].LastUsedAt == nil || !list[0].LastUsedAt.Equal(e.clock.now()) {
		t.Fatalf("list = %+v, %v", list, err)
	}

	if err := e.s.DeleteAPIToken(ctx, e.org.ID+1, tok.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete from another org = %v", err)
	}
	if err := e.s.DeleteAPIToken(ctx, e.org.ID, tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.APITokenByHash(ctx, "h1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted token = %v", err)
	}
}
