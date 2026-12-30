-- +goose Up
-- How a release's sessions and requests ended, counted per hour. Outcomes are exclusive: a
-- session that had errors and then crashed counts once, as crashed.
CREATE TABLE health_buckets (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id   BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    release      TEXT NOT NULL,
    environment  TEXT NOT NULL,
    kind         TEXT NOT NULL,
    hour         BIGINT NOT NULL,
    healthy      BIGINT NOT NULL DEFAULT 0,
    errored      BIGINT NOT NULL DEFAULT 0,
    abnormal     BIGINT NOT NULL DEFAULT 0,
    unhandled    BIGINT NOT NULL DEFAULT 0,
    crashed      BIGINT NOT NULL DEFAULT 0,
    UNIQUE (project_id, release, environment, kind, hour)
);
CREATE INDEX health_buckets_hour ON health_buckets (project_id, hour);

-- Sessions that may still report, so an update moves the session's count to a worse outcome
-- instead of counting it again. Kept for a day after the last update.
CREATE TABLE health_sessions (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id   BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    session_id   TEXT NOT NULL,
    release      TEXT NOT NULL,
    environment  TEXT NOT NULL,
    kind         TEXT NOT NULL,
    hour         BIGINT NOT NULL,
    user_hash    TEXT,
    outcome      INTEGER NOT NULL,
    updated_at   BIGINT NOT NULL,
    UNIQUE (project_id, session_id)
);
CREATE INDEX health_sessions_updated_at ON health_sessions (updated_at);

-- Who used a release each day, by a hash of their ID, with the worst outcome they saw.
CREATE TABLE health_users (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id   BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    release      TEXT NOT NULL,
    environment  TEXT NOT NULL,
    day          BIGINT NOT NULL,
    user_hash    TEXT NOT NULL,
    outcome      INTEGER NOT NULL,
    UNIQUE (project_id, release, environment, day, user_hash)
);
CREATE INDEX health_users_day ON health_users (project_id, day);

-- +goose Down
DROP TABLE health_users;
DROP TABLE health_sessions;
DROP TABLE health_buckets;
