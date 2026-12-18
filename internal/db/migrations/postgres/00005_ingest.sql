-- +goose Up
ALTER TABLE projects ADD COLUMN received_events BIGINT NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN first_event_at BIGINT;
ALTER TABLE projects ADD COLUMN last_event_at BIGINT;

ALTER TABLE project_keys ADD COLUMN rate_limit_count INTEGER;
ALTER TABLE project_keys ADD COLUMN rate_limit_window_seconds INTEGER;

CREATE TABLE ingest_queue (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id   BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    kind         TEXT NOT NULL,
    event_id     TEXT NOT NULL,
    payload      BYTEA NOT NULL,
    received_at  BIGINT NOT NULL,
    available_at BIGINT NOT NULL,
    claimed_by   TEXT,
    attempts     INTEGER NOT NULL DEFAULT 0,
    last_error   TEXT
);
CREATE INDEX ingest_queue_ready ON ingest_queue (kind, available_at, id);
CREATE INDEX ingest_queue_project_id ON ingest_queue (project_id);

-- +goose Down
DROP TABLE ingest_queue;
ALTER TABLE project_keys DROP COLUMN rate_limit_window_seconds;
ALTER TABLE project_keys DROP COLUMN rate_limit_count;
ALTER TABLE projects DROP COLUMN last_event_at;
ALTER TABLE projects DROP COLUMN first_event_at;
ALTER TABLE projects DROP COLUMN received_events;
