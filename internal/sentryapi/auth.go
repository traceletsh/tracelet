package sentryapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/store"
)

// touchInterval spaces out recording when a token was last used, so every request of a build
// does not write.
const touchInterval = time.Minute

var (
	errNoToken      = &Error{Status: http.StatusUnauthorized, Message: "Send an organization token as Authorization: Bearer <token>."}
	errBadToken     = &Error{Status: http.StatusUnauthorized, Message: "This token is not valid. It may have been revoked."}
	errExpiredToken = &Error{Status: http.StatusUnauthorized, Message: "This token has expired. Create a new one in the organization's settings."}
	errTokenScope   = &Error{Status: http.StatusForbidden, Message: "This token is not allowed to do that."}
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
