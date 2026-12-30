-- +goose Up
-- Whether secrets, such as passwords, tokens and card numbers, are taken out of what the
-- project's apps send before it is stored.
ALTER TABLE projects ADD COLUMN scrub_data BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down
ALTER TABLE projects DROP COLUMN scrub_data;
