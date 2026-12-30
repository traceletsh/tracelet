-- +goose NO TRANSACTION
-- +goose Up
-- SQLite cannot change a CHECK constraint, so the table is rebuilt. Foreign keys are off while
-- it is, or dropping the old table would delete every row that references an issue; the
-- pragma only takes effect outside a transaction.
PRAGMA foreign_keys = OFF;
BEGIN;
CREATE TABLE issues_new (
    id                       INTEGER PRIMARY KEY,
    project_id               BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    number                   BIGINT NOT NULL,
    type                     TEXT NOT NULL CHECK (type IN ('error', 'message')),
    title                    TEXT NOT NULL,
    culprit                  TEXT NOT NULL,
    level                    TEXT NOT NULL,
    priority                 TEXT NOT NULL CHECK (priority IN ('high', 'medium', 'low')),
    platform                 TEXT NOT NULL,
    metadata                 TEXT NOT NULL,
    status                   TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved', 'resolved', 'ignored')),
    resolved_at              BIGINT,
    resolved_in_release      TEXT,
    regressed_at             BIGINT,
    first_seen_at            BIGINT NOT NULL,
    last_seen_at             BIGINT NOT NULL,
    times_seen               BIGINT NOT NULL DEFAULT 0,
    users_seen               BIGINT NOT NULL DEFAULT 0,
    first_release            TEXT,
    last_release             TEXT,
    grouping_version         INTEGER NOT NULL,
    created_at               BIGINT NOT NULL,
    updated_at               BIGINT NOT NULL,
    assignee_id              BIGINT,
    resolved_in_next_release BOOLEAN NOT NULL DEFAULT FALSE,
    snooze_until             BIGINT,
    snooze_until_events      BIGINT,
    snooze_until_users       BIGINT,
    UNIQUE (project_id, number)
);
INSERT INTO issues_new (id, project_id, number, type, title, culprit, level, priority, platform, metadata, status, resolved_at, resolved_in_release, regressed_at, first_seen_at, last_seen_at, times_seen, users_seen, first_release, last_release, grouping_version, created_at, updated_at, assignee_id, resolved_in_next_release, snooze_until, snooze_until_events, snooze_until_users)
SELECT id, project_id, number, CASE type WHEN 'default' THEN 'message' ELSE type END, title, culprit, level, priority, platform, metadata, status, resolved_at, resolved_in_release, regressed_at, first_seen_at, last_seen_at, times_seen, users_seen, first_release, last_release, grouping_version, created_at, updated_at, assignee_id, resolved_in_next_release, snooze_until, snooze_until_events, snooze_until_users FROM issues;
DROP TABLE issues;
ALTER TABLE issues_new RENAME TO issues;
CREATE INDEX issues_project_last_seen ON issues (project_id, last_seen_at);
CREATE INDEX issues_project_status_last_seen ON issues (project_id, status, last_seen_at);
CREATE INDEX issues_assignee_id ON issues (assignee_id);
CREATE INDEX issues_snooze_until ON issues (snooze_until) WHERE snooze_until IS NOT NULL;
COMMIT;
PRAGMA foreign_keys = ON;

-- +goose Down
PRAGMA foreign_keys = OFF;
BEGIN;
CREATE TABLE issues_new (
    id                       INTEGER PRIMARY KEY,
    project_id               BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    number                   BIGINT NOT NULL,
    type                     TEXT NOT NULL CHECK (type IN ('error', 'default')),
    title                    TEXT NOT NULL,
    culprit                  TEXT NOT NULL,
    level                    TEXT NOT NULL,
    priority                 TEXT NOT NULL CHECK (priority IN ('high', 'medium', 'low')),
    platform                 TEXT NOT NULL,
    metadata                 TEXT NOT NULL,
    status                   TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved', 'resolved', 'ignored')),
    resolved_at              BIGINT,
    resolved_in_release      TEXT,
    regressed_at             BIGINT,
    first_seen_at            BIGINT NOT NULL,
    last_seen_at             BIGINT NOT NULL,
    times_seen               BIGINT NOT NULL DEFAULT 0,
    users_seen               BIGINT NOT NULL DEFAULT 0,
    first_release            TEXT,
    last_release             TEXT,
    grouping_version         INTEGER NOT NULL,
    created_at               BIGINT NOT NULL,
    updated_at               BIGINT NOT NULL,
    assignee_id              BIGINT,
    resolved_in_next_release BOOLEAN NOT NULL DEFAULT FALSE,
    snooze_until             BIGINT,
    snooze_until_events      BIGINT,
    snooze_until_users       BIGINT,
    UNIQUE (project_id, number)
);
INSERT INTO issues_new (id, project_id, number, type, title, culprit, level, priority, platform, metadata, status, resolved_at, resolved_in_release, regressed_at, first_seen_at, last_seen_at, times_seen, users_seen, first_release, last_release, grouping_version, created_at, updated_at, assignee_id, resolved_in_next_release, snooze_until, snooze_until_events, snooze_until_users)
SELECT id, project_id, number, CASE type WHEN 'message' THEN 'default' ELSE type END, title, culprit, level, priority, platform, metadata, status, resolved_at, resolved_in_release, regressed_at, first_seen_at, last_seen_at, times_seen, users_seen, first_release, last_release, grouping_version, created_at, updated_at, assignee_id, resolved_in_next_release, snooze_until, snooze_until_events, snooze_until_users FROM issues;
DROP TABLE issues;
ALTER TABLE issues_new RENAME TO issues;
CREATE INDEX issues_project_last_seen ON issues (project_id, last_seen_at);
CREATE INDEX issues_project_status_last_seen ON issues (project_id, status, last_seen_at);
CREATE INDEX issues_assignee_id ON issues (assignee_id);
CREATE INDEX issues_snooze_until ON issues (snooze_until) WHERE snooze_until IS NOT NULL;
COMMIT;
PRAGMA foreign_keys = ON;
