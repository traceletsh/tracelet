-- +goose Up
-- Organization tokens for tools like sentry-cli. Only a hash of each token is kept; the last
-- characters are kept to tell tokens apart.
CREATE TABLE api_tokens (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    token_hash      TEXT NOT NULL UNIQUE,
    last_characters TEXT NOT NULL,
    scopes          TEXT NOT NULL,
    created_by      BIGINT REFERENCES users (id) ON DELETE SET NULL,
    created_at      BIGINT NOT NULL,
    last_used_at    BIGINT,
    expires_at      BIGINT
);
CREATE INDEX api_tokens_organization_id ON api_tokens (organization_id);
CREATE INDEX api_tokens_created_by ON api_tokens (created_by);

-- +goose Down
DROP TABLE api_tokens;
