package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// ScopeCI lets a token do what a build needs: upload source maps and read the organization.
const ScopeCI = "org:ci"

type APIToken struct {
	ID             int64
	OrganizationID int64
	// OrgSlug is the organization's slug now, which can differ from the one in the token.
	OrgSlug        string
	Name           string
	LastCharacters string
	Scopes         []string
	CreatedBy      *TokenCreator
	CreatedAt      time.Time
	LastUsedAt     *time.Time
	ExpiresAt      *time.Time
}

// TokenCreator is nil once the user who made the token is deleted; the token keeps working.
type TokenCreator struct {
	ID   int64
	Name string
}

func (t APIToken) HasScope(scope string) bool { return slices.Contains(t.Scopes, scope) }

func (t APIToken) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

type NewAPIToken struct {
	Name           string
	Hash           string
	LastCharacters string
	Scopes         []string
	CreatedBy      int64
	ExpiresAt      *time.Time
}

//nolint:gosec // a query, not a credential
const tokenSelect = `
	SELECT t.id, t.organization_id, o.slug, t.name, t.last_characters, t.scopes, t.created_by, u.name,
		t.created_at, t.last_used_at, t.expires_at
	FROM api_tokens t
	JOIN organizations o ON o.id = t.organization_id
	LEFT JOIN users u ON u.id = t.created_by`

func scanToken(row interface{ Scan(...any) error }) (APIToken, error) {
	var (
		t                 APIToken
		scopes            string
		creatorID         sql.NullInt64
		creatorName       sql.NullString
		created           int64
		lastUsed, expires sql.NullInt64
	)
	err := row.Scan(&t.ID, &t.OrganizationID, &t.OrgSlug, &t.Name, &t.LastCharacters, &scopes,
		&creatorID, &creatorName, &created, &lastUsed, &expires)
	if err != nil {
		return APIToken{}, err
	}
	t.Scopes = strings.Fields(scopes)
	if creatorID.Valid {
		t.CreatedBy = &TokenCreator{ID: creatorID.Int64, Name: creatorName.String}
	}
	t.CreatedAt, t.LastUsedAt, t.ExpiresAt = db.FromMillis(created), nullMillis(lastUsed), nullMillis(expires)
	return t, nil
}

func (q *queries) APITokens(ctx context.Context, orgID int64) ([]APIToken, error) {
	rows, err := q.query(ctx, tokenSelect+` WHERE t.organization_id = ? ORDER BY t.created_at DESC, t.id DESC`, orgID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []APIToken{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// APITokenByHash finds the token whatever its expiry; callers decide what an expired one means.
func (q *queries) APITokenByHash(ctx context.Context, hash string) (APIToken, error) {
	t, err := scanToken(q.queryRow(ctx, tokenSelect+` WHERE t.token_hash = ?`, hash))
	return t, notFound(err)
}

func (q *queries) CreateAPIToken(ctx context.Context, orgID int64, n NewAPIToken) (APIToken, error) {
	var expires sql.NullInt64
	if n.ExpiresAt != nil {
		expires = sql.NullInt64{Int64: db.Millis(*n.ExpiresAt), Valid: true}
	}
	var id int64
	err := q.writeRow(ctx, `
		INSERT INTO api_tokens (organization_id, name, token_hash, last_characters, scopes, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`, orgID, n.Name, n.Hash, n.LastCharacters, strings.Join(n.Scopes, " "), n.CreatedBy,
		q.nowMillis(), expires).Scan(&id)
	if err != nil {
		return APIToken{}, conflict(err)
	}
	t, err := scanToken(q.queryRow(ctx, tokenSelect+` WHERE t.id = ?`, id))
	return t, notFound(err)
}

func (q *queries) DeleteAPIToken(ctx context.Context, orgID, id int64) error {
	return affectedOne(q.exec(ctx, `DELETE FROM api_tokens WHERE organization_id = ? AND id = ?`, orgID, id))
}

// TouchAPIToken records a use. Callers limit how often, so reads do not all become writes.
func (q *queries) TouchAPIToken(ctx context.Context, id int64, at time.Time) error {
	_, err := q.exec(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, db.Millis(at), id)
	return err
}
