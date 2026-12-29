package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/auth"
	"github.com/tracelet-sh/tracelet/internal/store"
)

// Organization tokens are managed by owners and admins only, like alerts: a token acts for the
// whole organization, not for the person who made it.

const (
	maxTokenNameLength = 64
	maxTokenDays       = 3650
)

type tokenJSON struct {
	ID             int64             `json:"id"`
	Name           string            `json:"name"`
	LastCharacters string            `json:"last_characters"`
	Scopes         []string          `json:"scopes"`
	CreatedBy      *tokenCreatorJSON `json:"created_by"`
	CreatedAt      time.Time         `json:"created_at"`
	LastUsedAt     *time.Time        `json:"last_used_at"`
	ExpiresAt      *time.Time        `json:"expires_at"`
	// Token is only in the response that creates it, with Env: the variables sentry-cli and the
	// bundler plugins need to upload to this server.
	Token string `json:"token,omitempty"`
	Env   string `json:"env,omitempty"`
}

type tokenCreatorJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func toToken(t store.APIToken) tokenJSON {
	out := tokenJSON{
		ID: t.ID, Name: t.Name, LastCharacters: t.LastCharacters, Scopes: t.Scopes,
		CreatedAt: t.CreatedAt, LastUsedAt: t.LastUsedAt, ExpiresAt: t.ExpiresAt,
	}
	if c := t.CreatedBy; c != nil {
		out.CreatedBy = &tokenCreatorJSON{ID: c.ID, Name: c.Name}
	}
	return out
}

func (a *API) requireManager(h func(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error) handlerFunc {
	return a.requireMember(func(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
		if !canManage(m.Role) {
			return errForbidden
		}
		return h(w, r, u, m)
	})
}

func (a *API) listTokens(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	tokens, err := a.store.APITokens(r.Context(), m.ID)
	if err != nil {
		return err
	}
	out := make([]tokenJSON, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, toToken(t))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type createTokenRequest struct {
	Name string `json:"name"`
	// ExpiresInDays is nil for a token that never expires.
	ExpiresInDays *int `json:"expires_in_days"`
}

func (a *API) createToken(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
	var req createTokenRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	name := f.text("name", req.Name, maxTokenNameLength)
	now := a.now()
	var expires *time.Time
	if d := req.ExpiresInDays; d != nil {
		if *d < 1 || *d > maxTokenDays {
			f["expires_in_days"] = "Must be between 1 and 3650 days, or empty for no expiry."
		}
		t := now.AddDate(0, 0, *d)
		expires = &t
	}
	if err := f.err(); err != nil {
		return err
	}
	url := strings.TrimSuffix(a.publicURL.String(), "/")
	token, hash := auth.NewOrgToken(url, m.Slug, now)
	t, err := a.store.CreateAPIToken(r.Context(), m.ID, store.NewAPIToken{
		Name:           name,
		Hash:           hash,
		LastCharacters: token[len(token)-4:],
		Scopes:         []string{store.ScopeCI},
		CreatedBy:      u.ID,
		ExpiresAt:      expires,
	})
	if err != nil {
		return err
	}
	out := toToken(t)
	out.Token = token
	out.Env = "SENTRY_URL=" + url + "\nSENTRY_ORG=" + m.Slug + "\nSENTRY_AUTH_TOKEN=" + token + "\n"
	writeJSON(w, http.StatusCreated, out)
	return nil
}

func (a *API) deleteToken(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	id, err := pathID(r, "token")
	if err != nil {
		return err
	}
	if err := a.store.DeleteAPIToken(r.Context(), m.ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var (
	errNoToken = &Error{Status: http.StatusUnauthorized, Code: "unauthorized",
		Message: "Send an organization token as Authorization: Bearer <token>."}
	errBadToken = &Error{Status: http.StatusUnauthorized, Code: "invalid_token",
		Message: "This token is not valid. It may have been revoked."}
	errExpiredToken = &Error{Status: http.StatusUnauthorized, Code: "token_expired",
		Message: "This token has expired. Create a new one in the organization's settings."}
	errTokenScope = &Error{Status: http.StatusForbidden, Code: "forbidden",
		Message: "This token is not allowed to do that."}
)

// requireToken authenticates a request by its organization token and checks it carries scope.
// An {org} in the path must name the token's organization, by its slug now or by the slug it
// had when the token was made, so builds that still set the old slug keep working after a
// rename.
func (a *API) requireToken(scope string, h func(w http.ResponseWriter, r *http.Request, t store.APIToken) error) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		raw, ok := bearer(r)
		if !ok {
			return errNoToken
		}
		t, err := a.store.APITokenByHash(r.Context(), auth.HashToken(raw))
		if errors.Is(err, store.ErrNotFound) {
			return errBadToken
		}
		if err != nil {
			return err
		}
		now := a.now()
		if t.Expired(now) {
			return errExpiredToken
		}
		if !t.HasScope(scope) {
			return errTokenScope
		}
		if org := r.PathValue("org"); org != "" && org != t.OrgSlug {
			if p, ok := auth.ParseOrgToken(raw); !ok || p.Org != org {
				return errNotFound
			}
		}
		if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= touchInterval {
			// A failed touch must not fail the build that used the token.
			if err := a.store.TouchAPIToken(context.WithoutCancel(r.Context()), t.ID, now); err != nil {
				a.logger.WarnContext(r.Context(), "recording token use failed", "error", err)
			}
		}
		return h(w, r, t)
	}
}

func bearer(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}
