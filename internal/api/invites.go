package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/store"
)

func (a *API) listInvites(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	invites, err := a.store.PendingInvites(r.Context(), m.ID)
	if err != nil {
		return err
	}
	now := a.now()
	out := make([]inviteJSON, 0, len(invites))
	for _, inv := range invites {
		out = append(out, toInvite(inv, now))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type inviteRequest struct {
	Email string     `json:"email"`
	Role  store.Role `json:"role"`
}

// createInvite returns the invite link. Only the token's hash is stored, so this response is
// the only place the link ever appears; creating a new invite for the email replaces it.
func (a *API) createInvite(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	var req inviteRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	email := f.email("email", req.Email)
	f.role("role", req.Role)
	if err := f.err(); err != nil {
		return err
	}
	if !canAssign(m.Role, store.RoleMember, req.Role) {
		return errForbidden
	}
	switch existing, err := a.store.UserByEmail(r.Context(), email); {
	case err == nil:
		if _, err := a.store.Member(r.Context(), m.ID, existing.ID); err == nil {
			return invalid(fieldErrors{"email": "Already a member of this organization."})
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
	case !errors.Is(err, store.ErrNotFound):
		return err
	}

	token, hash := auth.NewToken()
	inv, err := a.store.CreateInvite(r.Context(), store.NewInvite{
		OrganizationID: m.ID,
		Email:          email,
		Role:           req.Role,
		TokenHash:      hash,
		InvitedBy:      u.ID,
		ExpiresAt:      a.now().Add(a.cfg.InviteTTL),
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"invite": toInvite(inv, a.now()),
		"url":    a.publicURL.String() + "/invite/" + token,
	})
	return nil
}

func (a *API) revokeInvite(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	id, err := strconv.ParseInt(r.PathValue("invite"), 10, 64)
	if err != nil {
		return errNotFound
	}
	if err := a.store.DeleteInvite(r.Context(), m.ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var errInviteInvalid = &Error{Status: http.StatusNotFound, Code: "invite_invalid", Message: "This invite link is invalid, has expired or has already been used."}

// getInvite lets the invite page show who is inviting whom before anyone logs in.
func (a *API) getInvite(w http.ResponseWriter, r *http.Request) error {
	inv, org, err := a.store.InviteByToken(r.Context(), auth.HashToken(r.PathValue("token")))
	if errors.Is(err, store.ErrInviteInvalid) {
		return errInviteInvalid
	}
	if err != nil {
		return err
	}
	_, err = a.store.UserByEmail(r.Context(), inv.Email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"organization":    map[string]string{"slug": org.Slug, "name": org.Name},
		"email":           inv.Email,
		"role":            inv.Role,
		"invited_by_name": inv.InvitedByName,
		"user_exists":     err == nil,
	})
	return nil
}

type acceptInviteRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

// acceptInvite joins the organization as the logged-in user, or creates the account when the
// invited email has none. An invite is only for the email it was sent to.
func (a *API) acceptInvite(w http.ResponseWriter, r *http.Request) error {
	hash := auth.HashToken(r.PathValue("token"))
	inv, _, err := a.store.InviteByToken(r.Context(), hash)
	if errors.Is(err, store.ErrInviteInvalid) {
		return errInviteInvalid
	}
	if err != nil {
		return err
	}

	if c, ok := currentFrom(r.Context()); ok {
		if c.user.Email != inv.Email {
			return &Error{Status: http.StatusForbidden, Code: "invite_email_mismatch", Message: "This invite is for " + inv.Email + ". Log out and accept it with that account."}
		}
		org, err := a.store.AcceptInvite(r.Context(), hash, c.user.ID)
		if errors.Is(err, store.ErrInviteInvalid) {
			return errInviteInvalid
		}
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"organization": map[string]string{"slug": org.Slug, "name": org.Name}})
		return nil
	}

	switch _, err := a.store.UserByEmail(r.Context(), inv.Email); {
	case err == nil:
		return &Error{Status: http.StatusUnauthorized, Code: "login_required", Message: "You already have an account. Log in to accept this invite."}
	case !errors.Is(err, store.ErrNotFound):
		return err
	}

	var req acceptInviteRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	nu, err := a.validateAccount(r.Context(), accountRequest{Name: req.Name, Email: inv.Email, Password: req.Password})
	if err != nil {
		return err
	}
	u, org, err := a.store.AcceptInviteAsNewUser(r.Context(), hash, nu)
	switch {
	case errors.Is(err, store.ErrInviteInvalid):
		return errInviteInvalid
	case errors.Is(err, store.ErrConflict):
		return &Error{Status: http.StatusUnauthorized, Code: "login_required", Message: "You already have an account. Log in to accept this invite."}
	case err != nil:
		return err
	}
	if err := a.startSession(r.Context(), w, r, u.ID); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"organization": map[string]string{"slug": org.Slug, "name": org.Name}})
	return nil
}
