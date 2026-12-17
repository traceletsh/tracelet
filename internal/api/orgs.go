package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// Role rules: owners can do anything; admins manage everyone except owners and cannot grant
// ownership; members can only view and leave.

func canManage(actor store.Role) bool {
	return actor == store.RoleOwner || actor == store.RoleAdmin
}

func canAssign(actor, target, newRole store.Role) bool {
	switch actor {
	case store.RoleOwner:
		return true
	case store.RoleAdmin:
		return target != store.RoleOwner && newRole != store.RoleOwner
	default:
		return false
	}
}

var errLastOwner = &Error{Status: http.StatusConflict, Code: "last_owner", Message: "An organization needs at least one owner. Make someone else an owner first."}

type organizationRequest struct {
	Name string `json:"name"`
}

func (a *API) createOrganization(w http.ResponseWriter, r *http.Request, u store.User) error {
	var req organizationRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	name := f.name("name", req.Name)
	if err := f.err(); err != nil {
		return err
	}
	o, err := a.store.CreateOrganization(r.Context(), name, u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, toOrganization(store.Membership{Organization: o, Role: store.RoleOwner}))
	return nil
}

func (a *API) updateOrganization(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	var req organizationRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	name := f.name("name", req.Name)
	if err := f.err(); err != nil {
		return err
	}
	if err := a.store.RenameOrganization(r.Context(), m.ID, name); err != nil {
		return err
	}
	m.Name = name
	writeJSON(w, http.StatusOK, toOrganization(m))
	return nil
}

func (a *API) listMembers(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	members, err := a.store.Members(r.Context(), m.ID)
	if err != nil {
		return err
	}
	out := make([]memberJSON, 0, len(members))
	for _, mem := range members {
		out = append(out, toMember(mem))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// targetMember loads the {user} path value as a member of the organization.
func (a *API) targetMember(r *http.Request, orgID int64) (store.Member, error) {
	id, err := strconv.ParseInt(r.PathValue("user"), 10, 64)
	if err != nil {
		return store.Member{}, errNotFound
	}
	return a.store.Member(r.Context(), orgID, id)
}

type memberRequest struct {
	Role store.Role `json:"role"`
}

func (a *API) updateMember(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	target, err := a.targetMember(r, m.ID)
	if err != nil {
		return err
	}
	var req memberRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	f.role("role", req.Role)
	if err := f.err(); err != nil {
		return err
	}
	if !canAssign(m.Role, target.Role, req.Role) {
		return errForbidden
	}
	err = a.store.SetMemberRole(r.Context(), m.ID, target.UserID, req.Role)
	if errors.Is(err, store.ErrLastOwner) {
		return errLastOwner
	}
	if err != nil {
		return err
	}
	target.Role = req.Role
	writeJSON(w, http.StatusOK, toMember(target))
	return nil
}

// removeMember also serves "leave organization" when the target is the caller.
func (a *API) removeMember(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
	target, err := a.targetMember(r, m.ID)
	if err != nil {
		return err
	}
	if target.UserID != u.ID && !canAssign(m.Role, target.Role, target.Role) {
		return errForbidden
	}
	err = a.store.RemoveMember(r.Context(), m.ID, target.UserID)
	if errors.Is(err, store.ErrLastOwner) {
		return errLastOwner
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
