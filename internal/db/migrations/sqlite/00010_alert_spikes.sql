-- +goose Up
-- A spike rule alerts when an issue gets spike_events events within spike_minutes.
ALTER TABLE alert_rules ADD COLUMN on_spike BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE alert_rules ADD COLUMN spike_events BIGINT;
ALTER TABLE alert_rules ADD COLUMN spike_minutes BIGINT;

-- What a spike alert reports, as counted when it was queued.
ALTER TABLE alert_deliveries ADD COLUMN spike_events BIGINT;
ALTER TABLE alert_deliveries ADD COLUMN spike_minutes BIGINT;

-- Spikes count an issue's recent events, and alert again only after a cooldown.
CREATE INDEX events_issue_received_at ON events (issue_id, received_at);
CREATE INDEX alert_deliveries_rule_issue ON alert_deliveries (rule_id, issue_id, created_at);

-- +goose Down
DROP INDEX alert_deliveries_rule_issue;
DROP INDEX events_issue_received_at;
ALTER TABLE alert_deliveries DROP COLUMN spike_minutes;
ALTER TABLE alert_deliveries DROP COLUMN spike_events;
ALTER TABLE alert_rules DROP COLUMN spike_minutes;
ALTER TABLE alert_rules DROP COLUMN spike_events;
ALTER TABLE alert_rules DROP COLUMN on_spike;
