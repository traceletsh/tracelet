package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/store"
)

func (a *API) instance(w http.ResponseWriter, r *http.Request) error {
	needsSetup, err := a.store.NeedsSetup(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup":         needsSetup,
		"signup_enabled":      a.cfg.SignupEnabled,
		"password_min_length": a.cfg.PasswordMinLength,
		"email_enabled":       a.email,
		"weekly_summary":      a.weeklySummary.json(),
	})
	return nil
}

type accountRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a *API) validateAccount(ctx context.Context, req accountRequest) (store.NewUser, error) {
	f := fieldErrors{}
	nu := store.NewUser{Name: f.name("name", req.Name), Email: f.email("email", req.Email)}
	if err := auth.ValidatePassword(req.Password, a.cfg.PasswordMinLength); err != nil {
		f["password"] = "Password " + err.Error() + "."
	}
	if err := f.err(); err != nil {
		return store.NewUser{}, err
	}
	hash, err := a.passwords.Hash(ctx, req.Password)
	if err != nil {
		return store.NewUser{}, err
	}
	nu.PasswordHash = hash
	return nu, nil
}

var errEmailTaken = invalid(fieldErrors{"email": "An account with this email already exists."})

// setup creates the first account. It is a superuser and the owner of a default organization.
func (a *API) setup(w http.ResponseWriter, r *http.Request) error {
	var req accountRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	nu, err := a.validateAccount(r.Context(), req)
	if err != nil {
		return err
	}
	nu.IsSuperuser = true
	u, _, err := a.store.Setup(r.Context(), nu)
	if errors.Is(err, store.ErrAlreadySetUp) {
		return &Error{Status: http.StatusConflict, Code: "already_set_up", Message: "Tracelet is already set up. Please log in."}
	}
	if err != nil {
		return err
	}
	return a.loggedIn(w, r, u, http.StatusCreated)
}

func (a *API) signup(w http.ResponseWriter, r *http.Request) error {
	if !a.cfg.SignupEnabled {
		return &Error{Status: http.StatusForbidden, Code: "signup_disabled", Message: "Sign-up is disabled on this instance. Ask an admin for an invite."}
	}
	needsSetup, err := a.store.NeedsSetup(r.Context())
	if err != nil {
		return err
	}
	if needsSetup {
		return &Error{Status: http.StatusConflict, Code: "needs_setup", Message: "Tracelet has not been set up yet."}
	}
	var req accountRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	nu, err := a.validateAccount(r.Context(), req)
	if err != nil {
		return err
	}
	u, _, err := a.store.SignUp(r.Context(), nu)
	if errors.Is(err, store.ErrConflict) {
		return errEmailTaken
	}
	if err != nil {
		return err
	}
	return a.loggedIn(w, r, u, http.StatusCreated)
}

func rateLimited(wait time.Duration) *Error {
	return &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Too many attempts. Please wait and try again.", RetryAfter: wait}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

var errInvalidCredentials = &Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "Invalid email or password."}

func (a *API) login(w http.ResponseWriter, r *http.Request) error {
	var req loginRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	email := store.NormalizeEmail(req.Email)
	// Limited per account, not per IP: behind a proxy every client shares one IP.
	key := email
	if ok, wait := a.limiter.Allow(key); !ok {
		return rateLimited(wait)
	}

	u, err := a.store.UserByEmail(r.Context(), email)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if err := a.passwords.VerifyMissing(r.Context(), req.Password); err != nil {
			return err
		}
		return errInvalidCredentials
	case err != nil:
		return err
	}
	if ok, err := a.passwords.Verify(r.Context(), req.Password, u.PasswordHash); err != nil {
		return err
	} else if !ok {
		return errInvalidCredentials
	}
	a.limiter.Reset(key)

	if err := a.store.RecordLogin(r.Context(), u.ID); err != nil {
		return err
	}
	if _, err := a.store.DeleteExpiredSessions(r.Context()); err != nil {
		return err
	}
	return a.loggedIn(w, r, u, http.StatusOK)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) error {
	if c, ok := currentFrom(r.Context()); ok {
		if err := a.store.DeleteSession(r.Context(), c.sessionID); err != nil {
			return err
		}
	}
	a.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) me(w http.ResponseWriter, r *http.Request, u store.User) error {
	return a.writeMe(w, r, u, http.StatusOK)
}

// loggedIn starts a session for u and responds with the same body as GET /me.
func (a *API) loggedIn(w http.ResponseWriter, r *http.Request, u store.User, status int) error {
	if err := a.startSession(r.Context(), w, r, u.ID); err != nil {
		return err
	}
	return a.writeMe(w, r, u, status)
}

func (a *API) writeMe(w http.ResponseWriter, r *http.Request, u store.User, status int) error {
	ms, err := a.store.Memberships(r.Context(), u.ID)
	if err != nil {
		return err
	}
	orgs := make([]organizationJSON, 0, len(ms))
	for _, m := range ms {
		orgs = append(orgs, toOrganization(m))
	}
	writeJSON(w, status, meJSON{User: toUser(u), Organizations: orgs})
	return nil
}
