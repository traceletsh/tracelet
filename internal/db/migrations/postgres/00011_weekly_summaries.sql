-- +goose Up
-- Members get the weekly summary email unless they turn it off for the organization.
ALTER TABLE organization_members ADD COLUMN weekly_summary BOOLEAN NOT NULL DEFAULT TRUE;

-- One row per member and week, written when the week's summary falls due, so each member gets
-- it once however many servers run and however often they restart. week_end is when the week
-- covered ended and the summary fell due.
CREATE TABLE weekly_summaries (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id         BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    week_end        BIGINT NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('pending', 'sent', 'skipped', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    available_at    BIGINT NOT NULL,
    last_error      TEXT,
    created_at      BIGINT NOT NULL,
    finished_at     BIGINT,
    UNIQUE (organization_id, week_end, user_id)
);
CREATE INDEX weekly_summaries_pending ON weekly_summaries (available_at) WHERE status = 'pending';
CREATE INDEX weekly_summaries_user_id ON weekly_summaries (user_id);
CREATE INDEX weekly_summaries_created_at ON weekly_summaries (created_at);

-- +goose Down
DROP TABLE weekly_summaries;
ALTER TABLE organization_members DROP COLUMN weekly_summary;
