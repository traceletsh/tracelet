-- +goose Up
-- Where and in which releases each issue was seen, and the values of its events' tags, so
-- issues can be filtered by them and an issue can show how its events split.
CREATE TABLE issue_environments (
    issue_id      BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    environment   TEXT NOT NULL,
    times_seen    BIGINT NOT NULL,
    first_seen_at BIGINT NOT NULL,
    last_seen_at  BIGINT NOT NULL,
    PRIMARY KEY (issue_id, environment)
);
CREATE INDEX issue_environments_environment ON issue_environments (environment);

CREATE TABLE issue_releases (
    issue_id      BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    release       TEXT NOT NULL,
    times_seen    BIGINT NOT NULL,
    first_seen_at BIGINT NOT NULL,
    last_seen_at  BIGINT NOT NULL,
    PRIMARY KEY (issue_id, release)
);
CREATE INDEX issue_releases_release ON issue_releases (release);

CREATE TABLE issue_tags (
    issue_id      BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    key           TEXT NOT NULL,
    value         TEXT NOT NULL,
    times_seen    BIGINT NOT NULL,
    first_seen_at BIGINT NOT NULL,
    last_seen_at  BIGINT NOT NULL,
    PRIMARY KEY (issue_id, key, value)
);
CREATE INDEX issue_tags_key_value ON issue_tags (key, value);

-- Events stored before these tables existed still count; their tags are not indexed.
INSERT INTO issue_environments (issue_id, environment, times_seen, first_seen_at, last_seen_at)
SELECT issue_id, environment, COUNT(*), MIN(timestamp), MAX(timestamp)
FROM events WHERE environment IS NOT NULL GROUP BY issue_id, environment;

INSERT INTO issue_releases (issue_id, release, times_seen, first_seen_at, last_seen_at)
SELECT issue_id, release, COUNT(*), MIN(timestamp), MAX(timestamp)
FROM events WHERE release IS NOT NULL GROUP BY issue_id, release;

-- No foreign key on the assignee: leaving the organization unassigns too, so the app clears
-- it either way.
ALTER TABLE issues ADD COLUMN assignee_id BIGINT;
CREATE INDEX issues_assignee_id ON issues (assignee_id);

-- Resolved in the next release: events from releases first seen after resolving reopen it.
ALTER TABLE issues ADD COLUMN resolved_in_next_release BOOLEAN NOT NULL DEFAULT FALSE;

-- An ignored issue comes back once any of these is reached: a time, a number of events, or a
-- number of users.
ALTER TABLE issues ADD COLUMN snooze_until BIGINT;
ALTER TABLE issues ADD COLUMN snooze_until_events BIGINT;
ALTER TABLE issues ADD COLUMN snooze_until_users BIGINT;

-- What users wrote about an error, from the feedback SDKs collect. event_id names the event it
-- is about, which may arrive before or after it; issue_id is filled in once that is known.
CREATE TABLE user_feedback (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    issue_id    BIGINT REFERENCES issues (id) ON DELETE CASCADE,
    event_id    TEXT,
    name        TEXT,
    email       TEXT,
    message     TEXT NOT NULL,
    url         TEXT,
    received_at BIGINT NOT NULL
);
CREATE INDEX user_feedback_project_event ON user_feedback (project_id, event_id);
CREATE INDEX user_feedback_issue_id ON user_feedback (issue_id);
CREATE INDEX user_feedback_received_at ON user_feedback (received_at);

-- +goose Down
DROP TABLE user_feedback;
ALTER TABLE issues DROP COLUMN snooze_until_users;
ALTER TABLE issues DROP COLUMN snooze_until_events;
ALTER TABLE issues DROP COLUMN snooze_until;
ALTER TABLE issues DROP COLUMN resolved_in_next_release;
DROP INDEX issues_assignee_id;
ALTER TABLE issues DROP COLUMN assignee_id;
DROP TABLE issue_tags;
DROP TABLE issue_releases;
DROP TABLE issue_environments;
