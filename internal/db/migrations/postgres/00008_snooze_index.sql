-- +goose Up
-- Snoozed issues are woken once their time has passed; only those few rows have a time.
CREATE INDEX issues_snooze_until ON issues (snooze_until) WHERE snooze_until IS NOT NULL;

-- +goose Down
DROP INDEX issues_snooze_until;
