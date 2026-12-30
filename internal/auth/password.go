// Package auth holds the building blocks of authentication: password hashing, opaque tokens and
// rate limiting.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// PasswordParams are argon2id costs. They are encoded into every hash, so changing them only
// affects new hashes and old ones keep verifying.
type PasswordParams struct {
	Memory      uint32 // KiB
	Iterations  uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// DefaultPasswordParams follow the OWASP recommendation for argon2id (19 MiB, 2 passes).
var DefaultPasswordParams = PasswordParams{Memory: 19 * 1024, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32}

const MaxPasswordLength = 256

var errMalformedHash = errors.New("malformed password hash")

func (p PasswordParams) Hash(password string) (string, error) {
	salt := make([]byte, p.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, p.Iterations, p.Memory, p.Parallelism, p.KeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Iterations,
		p.Parallelism, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

var b64 = base64.RawStdEncoding

// VerifyPassword reports whether password matches an encoded hash produced by Hash.
func VerifyPassword(password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errMalformedHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errMalformedHash
	}
	var p PasswordParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Iterations, &p.Parallelism); err != nil {
		return false, errMalformedHash
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, errMalformedHash
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, errMalformedHash
	}
	got := argon2.IDKey([]byte(password), salt, p.Iterations, p.Memory, p.Parallelism, uint32(len(want))) //nolint:gosec // len of a decoded hash
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// PasswordVerifier checks passwords and spends the same time on unknown accounts, so response
// times do not reveal which emails are registered. Each hash takes Params.Memory, so at most
// MaxConcurrent run at once and the others wait: a flood of logins slows down instead of running
// the server out of memory.
type PasswordVerifier struct {
	Params        PasswordParams
	MaxConcurrent int
	once          sync.Once
	slots         chan struct{}
	dummy         string
}

func (v *PasswordVerifier) init() {
	v.once.Do(func() {
		v.slots = make(chan struct{}, max(v.MaxConcurrent, 1))
		v.dummy, _ = v.Params.Hash("tracelet-dummy-password")
	})
}

func (v *PasswordVerifier) acquire(ctx context.Context) error {
	v.init()
	select {
	case v.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (v *PasswordVerifier) release() { <-v.slots }

func (v *PasswordVerifier) Hash(ctx context.Context, password string) (string, error) {
	if err := v.acquire(ctx); err != nil {
		return "", err
	}
	defer v.release()
	return v.Params.Hash(password)
}

func (v *PasswordVerifier) Verify(ctx context.Context, password, encoded string) (bool, error) {
	if err := v.acquire(ctx); err != nil {
		return false, err
	}
	defer v.release()
	ok, err := VerifyPassword(password, encoded)
	return err == nil && ok, nil
}

// VerifyMissing burns the time of one verification and always fails.
func (v *PasswordVerifier) VerifyMissing(ctx context.Context, password string) error {
	if err := v.acquire(ctx); err != nil {
		return err
	}
	defer v.release()
	_, _ = VerifyPassword(password, v.dummy)
	return nil
}

// ValidatePassword enforces length only; NIST SP 800-63B advises against composition rules.
func ValidatePassword(password string, minLength int) error {
	n := utf8.RuneCountInString(password)
	switch {
	case n < minLength:
		return fmt.Errorf("must be at least %d characters", minLength)
	case n > MaxPasswordLength:
		return fmt.Errorf("must be at most %d characters", MaxPasswordLength)
	}
	return nil
}
