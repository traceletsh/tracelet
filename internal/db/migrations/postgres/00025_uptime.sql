-- +goose Up
-- Uptime checks: a URL Tracelet requests on an interval. State, failures, oks and streak_since
-- follow the latest results, as a cron monitor's environments do.
CREATE TABLE uptime_checks (
    id                  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id          BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name                TEXT NOT NULL,
    url                 TEXT NOT NULL,
    method              TEXT NOT NULL,
    interval_seconds    INTEGER NOT NULL,
    timeout_seconds     INTEGER NOT NULL,
    expected_status     TEXT NOT NULL,
    body_contains       TEXT,
    environment         TEXT NOT NULL,
    trace_requests      BOOLEAN NOT NULL DEFAULT FALSE,
    failure_threshold   INTEGER NOT NULL,
    recovery_threshold  INTEGER NOT NULL,
    muted               BOOLEAN NOT NULL DEFAULT FALSE,
    paused              BOOLEAN NOT NULL DEFAULT FALSE,
    state               TEXT NOT NULL,
    failures            INTEGER NOT NULL DEFAULT 0,
    oks                 INTEGER NOT NULL DEFAULT 0,
    -- When the latest run of failures or successes began.
    streak_since        BIGINT,
    next_run_at         BIGINT NOT NULL,
    last_checked_at     BIGINT,
    cert_expires_at     BIGINT,
    created_at          BIGINT NOT NULL
);
CREATE INDEX uptime_checks_project ON uptime_checks (project_id);
CREATE INDEX uptime_checks_due ON uptime_checks (next_run_at) WHERE NOT paused;

CREATE TABLE uptime_results (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    check_id       BIGINT NOT NULL REFERENCES uptime_checks (id) ON DELETE CASCADE,
    checked_at     BIGINT NOT NULL,
    ok             BOOLEAN NOT NULL,
    status_code    INTEGER,
    duration_ms    BIGINT NOT NULL,
    reason         TEXT,
    detail         TEXT,
    trace_id       TEXT
);
CREATE INDEX uptime_results_history ON uptime_results (check_id, checked_at);
CREATE INDEX uptime_results_checked_at ON uptime_results (checked_at);

-- Results counted by hour, so uptime over weeks is read without scanning every result.
-- duration_ms adds up the response times of the checks that passed.
CREATE TABLE uptime_hours (
    check_id     BIGINT NOT NULL REFERENCES uptime_checks (id) ON DELETE CASCADE,
    hour         BIGINT NOT NULL,
    checks       INTEGER NOT NULL,
    failures     INTEGER NOT NULL,
    duration_ms  BIGINT NOT NULL,
    PRIMARY KEY (check_id, hour)
);
CREATE INDEX uptime_hours_hour ON uptime_hours (hour);

-- The times a check was down, as its failure and recovery thresholds decide.
CREATE TABLE uptime_downtimes (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    check_id    BIGINT NOT NULL REFERENCES uptime_checks (id) ON DELETE CASCADE,
    started_at  BIGINT NOT NULL,
    ended_at    BIGINT,
    reason      TEXT NOT NULL
);
CREATE INDEX uptime_downtimes_check ON uptime_downtimes (check_id, started_at);

-- +goose Down
DROP TABLE uptime_downtimes;
DROP TABLE uptime_hours;
DROP TABLE uptime_results;
DROP TABLE uptime_checks;
