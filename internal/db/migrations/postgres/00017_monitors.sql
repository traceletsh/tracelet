-- +goose Up
-- Cron monitors: a schedule a job checks in against. Schedule is a crontab expression, or for
-- intervals a count and unit such as "2 hour"; a monitor without one is never missed.
CREATE TABLE monitors (
    id                  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id          BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    slug                TEXT NOT NULL,
    name                TEXT NOT NULL,
    schedule_type       TEXT,
    schedule            TEXT,
    timezone            TEXT NOT NULL,
    checkin_margin      INTEGER NOT NULL,
    max_runtime         INTEGER NOT NULL,
    failure_threshold   INTEGER NOT NULL,
    recovery_threshold  INTEGER NOT NULL,
    muted               BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          BIGINT NOT NULL,
    UNIQUE (project_id, slug)
);

-- A job runs apart in each environment, so each keeps its own state.
CREATE TABLE monitor_environments (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    monitor_id        BIGINT NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    environment       TEXT NOT NULL,
    status            TEXT NOT NULL,
    last_checkin_at   BIGINT,
    next_expected_at  BIGINT,
    failures          INTEGER NOT NULL DEFAULT 0,
    oks               INTEGER NOT NULL DEFAULT 0,
    UNIQUE (monitor_id, environment)
);
CREATE INDEX monitor_environments_next_expected ON monitor_environments (next_expected_at)
    WHERE next_expected_at IS NOT NULL;

-- One run of a job. Missed check-ins are rows too, with expected_at and no start from the job.
CREATE TABLE monitor_checkins (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    monitor_id   BIGINT NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    environment  TEXT NOT NULL,
    check_in_id  TEXT NOT NULL,
    status       TEXT NOT NULL,
    started_at   BIGINT NOT NULL,
    finished_at  BIGINT,
    duration_ms  BIGINT,
    expected_at  BIGINT,
    release      TEXT,
    trace_id     TEXT,
    received_at  BIGINT NOT NULL,
    UNIQUE (monitor_id, check_in_id)
);
CREATE INDEX monitor_checkins_history ON monitor_checkins (monitor_id, environment, started_at);
CREATE INDEX monitor_checkins_running ON monitor_checkins (started_at) WHERE status = 'in_progress';
CREATE INDEX monitor_checkins_received_at ON monitor_checkins (received_at);

-- +goose Down
DROP TABLE monitor_checkins;
DROP TABLE monitor_environments;
DROP TABLE monitors;
