-- +goose Up
ALTER TABLE organizations ADD COLUMN retention_days INTEGER;

-- Kept apart from projects so numbering issues never waits on ingestion updating a project.
CREATE TABLE issue_counters (
    project_id  BIGINT PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
    last_number BIGINT NOT NULL
);

CREATE TABLE releases (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id    BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    version       TEXT NOT NULL,
    first_seen_at BIGINT NOT NULL,
    last_seen_at  BIGINT NOT NULL,
    UNIQUE (project_id, version)
);

CREATE TABLE environments (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id    BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    first_seen_at BIGINT NOT NULL,
    last_seen_at  BIGINT NOT NULL,
    UNIQUE (project_id, name)
);

CREATE TABLE issues (
    id                  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id          BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    number              BIGINT NOT NULL,
    type                TEXT NOT NULL CHECK (type IN ('error', 'default')),
    title               TEXT NOT NULL,
    culprit             TEXT NOT NULL,
    level               TEXT NOT NULL,
    priority            TEXT NOT NULL CHECK (priority IN ('high', 'medium', 'low')),
    platform            TEXT NOT NULL,
    metadata            TEXT NOT NULL,
    status              TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved', 'resolved', 'ignored')),
    resolved_at         BIGINT,
    resolved_in_release TEXT,
    regressed_at        BIGINT,
    first_seen_at       BIGINT NOT NULL,
    last_seen_at        BIGINT NOT NULL,
    times_seen          BIGINT NOT NULL DEFAULT 0,
    users_seen          BIGINT NOT NULL DEFAULT 0,
    first_release       TEXT,
    last_release        TEXT,
    grouping_version    INTEGER NOT NULL,
    created_at          BIGINT NOT NULL,
    updated_at          BIGINT NOT NULL,
    UNIQUE (project_id, number)
);
CREATE INDEX issues_project_last_seen ON issues (project_id, last_seen_at);
CREATE INDEX issues_project_status_last_seen ON issues (project_id, status, last_seen_at);

CREATE TABLE issue_hashes (
    project_id BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    hash       TEXT NOT NULL,
    issue_id   BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (project_id, hash)
);
CREATE INDEX issue_hashes_issue_id ON issue_hashes (issue_id);

CREATE TABLE events (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    issue_id    BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    event_id    TEXT NOT NULL,
    timestamp   BIGINT NOT NULL,
    received_at BIGINT NOT NULL,
    level       TEXT NOT NULL,
    title       TEXT NOT NULL,
    release     TEXT,
    environment TEXT,
    trace_id    TEXT,
    payload     BYTEA NOT NULL,
    UNIQUE (project_id, event_id)
);
CREATE INDEX events_issue_id ON events (issue_id, id);
CREATE INDEX events_project_received_at ON events (project_id, received_at);

CREATE TABLE issue_hourly (
    issue_id BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    hour     BIGINT NOT NULL,
    count    BIGINT NOT NULL,
    PRIMARY KEY (issue_id, hour)
);

CREATE TABLE issue_users (
    issue_id      BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    user_key      TEXT NOT NULL,
    first_seen_at BIGINT NOT NULL,
    last_seen_at  BIGINT NOT NULL,
    PRIMARY KEY (issue_id, user_key)
);
CREATE INDEX issue_users_last_seen_at ON issue_users (last_seen_at);

CREATE TABLE ingest_failed (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    event_id    TEXT NOT NULL,
    payload     BYTEA NOT NULL,
    received_at BIGINT NOT NULL,
    attempts    INTEGER NOT NULL,
    last_error  TEXT NOT NULL,
    failed_at   BIGINT NOT NULL
);
CREATE INDEX ingest_failed_failed_at ON ingest_failed (failed_at);
CREATE INDEX ingest_failed_project_id ON ingest_failed (project_id);

-- +goose Down
DROP TABLE ingest_failed;
DROP TABLE issue_users;
DROP TABLE issue_hourly;
DROP TABLE events;
DROP TABLE issue_hashes;
DROP TABLE issues;
DROP TABLE environments;
DROP TABLE releases;
DROP TABLE issue_counters;
ALTER TABLE organizations DROP COLUMN retention_days;
