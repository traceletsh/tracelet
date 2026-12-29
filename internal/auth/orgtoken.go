package auth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

// OrgTokenPrefix marks organization tokens, so secret scanners and people can tell them apart.
const OrgTokenPrefix = "tracelet_"

// OrgTokenPayload is the readable part of an organization token: where it was issued and for
// which organization. It is not secret and not a credential by itself: the whole token is
// hashed and looked up.
type OrgTokenPayload struct {
	IssuedAt int64  `json:"iat"`
	URL      string `json:"url"`
	Org      string `json:"org"`
}

// NewOrgToken returns tracelet_<payload>_<secret> and the hash to store. The payload is in
// standard base64, which has no underscore, so the token splits at the first one.
func NewOrgToken(url, org string, now time.Time) (token, hash string) {
	payload, _ := json.Marshal(OrgTokenPayload{IssuedAt: now.Unix(), URL: url, Org: org})
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	token = OrgTokenPrefix + base64.RawStdEncoding.EncodeToString(payload) + "_" +
		base64.RawURLEncoding.EncodeToString(secret)
	return token, HashToken(token)
}

// ParseOrgToken reads the payload of an organization token, reporting false for anything
// that is not one.
func ParseOrgToken(token string) (OrgTokenPayload, bool) {
	rest, ok := strings.CutPrefix(token, OrgTokenPrefix)
	if !ok {
		return OrgTokenPayload{}, false
	}
	encoded, secret, ok := strings.Cut(rest, "_")
	if !ok || secret == "" {
		return OrgTokenPayload{}, false
	}
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return OrgTokenPayload{}, false
	}
	var p OrgTokenPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Org == "" {
		return OrgTokenPayload{}, false
	}
	return p, true
}
