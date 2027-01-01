package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/store"
)

const sessionCookie = "tracelet_session"

// touchInterval limits session writes to one per minute per session; sliding the expiry on
// every request would turn every read into a write.
const touchInterval = time.Minute

type ctxKey int

const currentKey ctxKey = iota

type current struct {
	user      store.User
	sessionID string
}

func currentFrom(ctx context.Context) (current, bool) {
	c, ok := ctx.Value(currentKey).(current)
	return c, ok
}

// withSession resolves the session cookie, if any, to a user. Invalid or expired cookies are
// cleared and the request continues anonymously.
func (a *API) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		c, err := a.resolveSession(r.Context(), w, cookie.Value)
		if err != nil {
			a.writeErr(w, r, err)
			return
		}
		if c == nil {
			a.clearSessionCookie(w)
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), currentKey, *c)))
	})
}

func (a *API) resolveSession(ctx context.Context, w http.ResponseWriter, token string) (*current, error) {
	id := auth.HashToken(token)
	sess, user, err := a.store.SessionUser(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := a.now()
	if !now.Before(sess.ExpiresAt) {
		_ = a.store.DeleteSession(ctx, id)
		return nil, nil
	}
	if now.Sub(sess.LastSeenAt) >= touchInterval {
		expires := now.Add(a.cfg.LoginSessionTTL)
		if err := a.store.TouchSession(ctx, id, now, expires); err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		a.setSessionCookie(w, token, expires)
	}
	return &current{user: user, sessionID: id}, nil
}

func (a *API) startSession(ctx context.Context, w http.ResponseWriter, r *http.Request, userID int64) error {
	token, id := auth.NewToken()
	now := a.now()
	expires := now.Add(a.cfg.LoginSessionTTL)
	err := a.store.CreateSession(ctx, store.Session{
		ID:         id,
		UserID:     userID,
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  expires,
		IP:         clientIP(r),
		UserAgent:  truncate(r.UserAgent(), 512),
	})
	if err != nil {
		return err
	}
	a.setSessionCookie(w, token, expires)
	return nil
}

func (a *API) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	a.writeCookie(w, token, expires, 0)
}

func (a *API) clearSessionCookie(w http.ResponseWriter) {
	a.writeCookie(w, "", time.Time{}, -1)
}

// writeCookie always sets HttpOnly and SameSite=Lax. Secure follows the public URL's scheme
// because browsers drop Secure cookies on plain-http self-hosts.
func (a *API) writeCookie(w http.ResponseWriter, value string, expires time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is conditional on purpose, see above
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		Expires:  expires,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   a.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *API) requireUser(h func(w http.ResponseWriter, r *http.Request, u store.User) error) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		c, ok := currentFrom(r.Context())
		if !ok {
			return errUnauthorized
		}
		return h(w, r, c.user)
	}
}

// requireMember loads the {org} path value as an organization the user belongs to. Outsiders
// get 404, not 403, so organization slugs cannot be probed.
func (a *API) requireMember(h func(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error) handlerFunc {
	return a.requireUser(func(w http.ResponseWriter, r *http.Request, u store.User) error {
		m, err := a.store.Membership(r.Context(), r.PathValue("org"), u.ID)
		if err != nil {
			return err
		}
		return h(w, r, u, m)
	})
}

// clientIP is the TCP peer, recorded on sessions. Behind a reverse proxy it is the proxy's
// address; honoring X-Forwarded-For needs a trusted-proxy setting, which does not exist yet.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// truncate also drops invalid UTF-8, which Postgres refuses to store in TEXT columns.
func truncate(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return strings.ToValidUTF8(s, "")
}
