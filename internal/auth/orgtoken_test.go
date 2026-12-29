package auth

import (
	"strings"
	"testing"
	"time"
)

func TestOrgToken(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 500_000_000, time.UTC)
	token, hash := NewOrgToken("https://tracelet.example.com", "acme", now)
	if !strings.HasPrefix(token, "tracelet_") || hash != HashToken(token) {
		t.Fatalf("token = %q, hash = %q", token, hash)
	}
	p, ok := ParseOrgToken(token)
	if !ok {
		t.Fatalf("ParseOrgToken(%q) failed", token)
	}
	want := OrgTokenPayload{IssuedAt: now.Unix(), URL: "https://tracelet.example.com", Org: "acme"}
	if p != want {
		t.Fatalf("payload = %+v, want %+v", p, want)
	}
	if other, _ := NewOrgToken("https://tracelet.example.com", "acme", now); other == token {
		t.Fatal("two tokens are the same")
	}
}

func TestParseOrgTokenRejects(t *testing.T) {
	for _, s := range []string{
		"",
		"abc",
		"tracelet_",
		"tracelet_bm90IGpzb24_secret",
		"tracelet_e30_secret",
		"tracelet_eyJvcmciOiJhY21lIn0",
		"sntrys_eyJvcmciOiJhY21lIn0_secret",
	} {
		if p, ok := ParseOrgToken(s); ok {
			t.Errorf("ParseOrgToken(%q) = %+v, want rejected", s, p)
		}
	}
	if p, ok := ParseOrgToken("tracelet_eyJvcmciOiJhY21lIn0_secret"); !ok || p.Org != "acme" {
		t.Fatalf("minimal token = %+v, %v", p, ok)
	}
}
