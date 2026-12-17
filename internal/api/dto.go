package api

import (
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tracelet-sh/tracelet/internal/store"
)

type userJSON struct {
	ID          int64  `json:"id"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	IsSuperuser bool   `json:"is_superuser"`
}

func toUser(u store.User) userJSON {
	return userJSON{ID: u.ID, Email: u.Email, Name: u.Name, IsSuperuser: u.IsSuperuser}
}

type organizationJSON struct {
	ID   int64      `json:"id"`
	Slug string     `json:"slug"`
	Name string     `json:"name"`
	Role store.Role `json:"role"`
}

func toOrganization(m store.Membership) organizationJSON {
	return organizationJSON{ID: m.ID, Slug: m.Slug, Name: m.Name, Role: m.Role}
}

type meJSON struct {
	User          userJSON           `json:"user"`
	Organizations []organizationJSON `json:"organizations"`
}

type memberJSON struct {
	UserID   int64      `json:"user_id"`
	Email    string     `json:"email"`
	Name     string     `json:"name"`
	Role     store.Role `json:"role"`
	JoinedAt time.Time  `json:"joined_at"`
}

func toMember(m store.Member) memberJSON {
	return memberJSON{UserID: m.UserID, Email: m.Email, Name: m.Name, Role: m.Role, JoinedAt: m.JoinedAt}
}

type inviteJSON struct {
	ID            int64      `json:"id"`
	Email         string     `json:"email"`
	Role          store.Role `json:"role"`
	InvitedByName string     `json:"invited_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	Expired       bool       `json:"expired"`
}

func toInvite(inv store.Invite, now time.Time) inviteJSON {
	return inviteJSON{
		ID:            inv.ID,
		Email:         inv.Email,
		Role:          inv.Role,
		InvitedByName: inv.InvitedByName,
		CreatedAt:     inv.CreatedAt,
		ExpiresAt:     inv.ExpiresAt,
		Expired:       !now.Before(inv.ExpiresAt),
	}
}

const (
	maxNameLength  = 100
	maxEmailLength = 254
)

// fieldErrors collects validation problems per input so forms can show them next to fields.
type fieldErrors map[string]string

func (f fieldErrors) err() error {
	if len(f) == 0 {
		return nil
	}
	return invalid(f)
}

func (f fieldErrors) name(field, value string) string {
	value = strings.TrimSpace(value)
	switch n := utf8.RuneCountInString(value); {
	case n == 0:
		f[field] = "Required."
	case n > maxNameLength:
		f[field] = "Must be at most 100 characters."
	}
	return value
}

func (f fieldErrors) email(field, value string) string {
	value = store.NormalizeEmail(value)
	addr, err := mail.ParseAddress(value)
	switch {
	case value == "":
		f[field] = "Required."
	case err != nil || addr.Address != value || len(value) > maxEmailLength:
		f[field] = "Enter a valid email address."
	}
	return value
}

func (f fieldErrors) role(field string, value store.Role) {
	if !value.Valid() {
		f[field] = "Must be owner, admin or member."
	}
}
