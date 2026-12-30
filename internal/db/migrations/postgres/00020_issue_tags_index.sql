-- +goose Up
-- No query looks tags up by key and value across issues; the index only slowed down saving them.
DROP INDEX issue_tags_key_value;

-- +goose Down
CREATE INDEX issue_tags_key_value ON issue_tags (key, value);
