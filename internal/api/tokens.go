package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/store"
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
