package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var fastParams = PasswordParams{Memory: 64, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}

func TestPasswordHashAndVerify(t *testing.T) {
	h, err := fastParams.Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("hash = %q", h)
	}
	if ok, err := VerifyPassword("correct horse", h); err != nil || !ok {
		t.Fatalf("verify correct = %v, %v", ok, err)
	}
	if ok, err := VerifyPassword("wrong", h); err != nil || ok {
		t.Fatalf("verify wrong = %v, %v", ok, err)
	}
	if h2, _ := fastParams.Hash("correct horse"); h2 == h {
		t.Fatal("hashes are not salted")
	}
}

func TestVerifyKeepsWorkingAfterParamsChange(t *testing.T) {
	old, _ := fastParams.Hash("pw")
	v := &PasswordVerifier{Params: PasswordParams{Memory: 128, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32}}
	if ok, err := v.Verify(t.Context(), "pw", old); !ok || err != nil {
		t.Fatal("hash with old params no longer verifies")
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	for _, h := range []string{"", "plain", "$argon2i$v=19$m=64,t=1,p=1$c2FsdA$a2V5", "$argon2id$v=18$m=64,t=1,p=1$c2FsdA$a2V5", "$argon2id$v=19$m=64,t=1,p=1$!!$a2V5", "$argon2id$v=19$m=64,t=1,p=1$c2FsdA$"} {
		if ok, err := VerifyPassword("x", h); err == nil || ok {
			t.Errorf("VerifyPassword(%q) = %v, %v", h, ok, err)
		}
	}
}

func TestVerifyMissingTakesAVerification(t *testing.T) {
	v := &PasswordVerifier{Params: fastParams}
	if err := v.VerifyMissing(t.Context(), "tracelet-dummy-password"); err != nil || v.dummy == "" {
		t.Fatalf("VerifyMissing = %v", err)
	}
}

func TestHashesWaitForASlot(t *testing.T) {
	v := &PasswordVerifier{Params: fastParams, MaxConcurrent: 1}
	if err := v.acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.Hash(ctx, "pw"); !errors.Is(err, context.Canceled) {
		t.Fatalf("hashed with every slot taken: %v", err)
	}
	v.release()
	if _, err := v.Hash(t.Context(), "pw"); err != nil {
		t.Fatal(err)
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("short", 8); err == nil {
		t.Error("short password accepted")
	}
	if err := ValidatePassword("ünïcødé!", 8); err != nil {
		t.Errorf("8-rune password rejected: %v", err)
	}
	if err := ValidatePassword(strings.Repeat("a", MaxPasswordLength+1), 8); err == nil {
		t.Error("overlong password accepted")
	}
}

func TestTokens(t *testing.T) {
	a, ah := NewToken()
	b, _ := NewToken()
	if a == b || len(a) != 43 {
		t.Fatalf("tokens %q %q", a, b)
	}
	if ah != HashToken(a) || len(ah) != 64 || ah == a {
		t.Fatalf("hash %q", ah)
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(3, time.Minute)
	l.now = func() time.Time { return now }

	for i := range 3 {
		if ok, _ := l.Allow("k"); !ok {
			t.Fatalf("attempt %d refused", i)
		}
	}
	ok, wait := l.Allow("k")
	if ok || wait <= 0 || wait > 20*time.Second {
		t.Fatalf("4th attempt = %v, wait %v", ok, wait)
	}
	if ok, _ := l.Allow("other"); !ok {
		t.Fatal("keys are not independent")
	}

	now = now.Add(20 * time.Second)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("no refill after a third of the window")
	}

	l.Reset("k")
	for range 3 {
		if ok, _ := l.Allow("k"); !ok {
			t.Fatal("reset did not restore attempts")
		}
	}
}

func TestLimiterSweepsIdleKeys(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(3, time.Minute)
	l.now = func() time.Time { return now }
	l.Allow("a")
	now = now.Add(2 * time.Minute)
	l.Allow("b")
	if _, ok := l.buckets["a"]; ok || len(l.buckets) != 1 {
		t.Fatalf("buckets = %v", l.buckets)
	}
}

func TestLimiterBoundsKeys(t *testing.T) {
	l := NewLimiter(1, time.Hour)
	l.maxKeys = 3
	for i := range 10 {
		l.Allow(fmt.Sprint("user", i))
	}
	if len(l.buckets) != 3 {
		t.Errorf("holds %d keys", len(l.buckets))
	}
}
