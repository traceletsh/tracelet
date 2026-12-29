-- +goose Up
-- Releases a build created ahead of its events, as sentry-cli and the bundler plugins do, and
-- when they were finalized. Both are null for releases only seen in events.
ALTER TABLE releases ADD COLUMN created_at BIGINT;
ALTER TABLE releases ADD COLUMN released_at BIGINT;

-- Each time a release went out to an environment, as builds report it.
CREATE TABLE deploys (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    release_id  BIGINT NOT NULL REFERENCES releases (id) ON DELETE CASCADE,
    environment TEXT NOT NULL,
    name        TEXT,
    url         TEXT,
    started_at  BIGINT,
    finished_at BIGINT NOT NULL,
    created_at  BIGINT NOT NULL
);
CREATE INDEX deploys_release_id ON deploys (release_id);

-- +goose Down
DROP TABLE deploys;
ALTER TABLE releases DROP COLUMN released_at;
ALTER TABLE releases DROP COLUMN created_at;
