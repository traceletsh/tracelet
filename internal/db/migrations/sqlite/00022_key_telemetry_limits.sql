-- +goose Up
-- A client key's own limits on spans and log records, apart from its limit on errors. Unset
-- falls back to the server's defaults.
ALTER TABLE project_keys ADD COLUMN span_rate_limit_count INTEGER;
ALTER TABLE project_keys ADD COLUMN span_rate_limit_window_seconds INTEGER;
ALTER TABLE project_keys ADD COLUMN log_rate_limit_count INTEGER;
ALTER TABLE project_keys ADD COLUMN log_rate_limit_window_seconds INTEGER;

-- +goose Down
ALTER TABLE project_keys DROP COLUMN log_rate_limit_window_seconds;
ALTER TABLE project_keys DROP COLUMN log_rate_limit_count;
ALTER TABLE project_keys DROP COLUMN span_rate_limit_window_seconds;
ALTER TABLE project_keys DROP COLUMN span_rate_limit_count;
