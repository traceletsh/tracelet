-- +goose Up
-- Where an organization's alerts go: a Slack incoming webhook or any HTTP endpoint. Webhook
-- bodies are signed with secret so receivers can check they came from here.
CREATE TABLE alert_channels (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL,
    url             TEXT NOT NULL,
    secret          TEXT,
    created_at      BIGINT NOT NULL,
    updated_at      BIGINT NOT NULL
);
CREATE INDEX alert_channels_organization_id ON alert_channels (organization_id);

-- What to alert on. A rule without a project covers every project of the organization.
CREATE TABLE alert_rules (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    project_id      BIGINT REFERENCES projects (id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    on_new_issue    BOOLEAN NOT NULL,
    on_regression   BOOLEAN NOT NULL,
    enabled         BOOLEAN NOT NULL,
    created_at      BIGINT NOT NULL,
    updated_at      BIGINT NOT NULL
);
CREATE INDEX alert_rules_organization_id ON alert_rules (organization_id);
CREATE INDEX alert_rules_project_id ON alert_rules (project_id);

CREATE TABLE alert_rule_channels (
    rule_id    BIGINT NOT NULL REFERENCES alert_rules (id) ON DELETE CASCADE,
    channel_id BIGINT NOT NULL REFERENCES alert_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, channel_id)
);
CREATE INDEX alert_rule_channels_channel_id ON alert_rule_channels (channel_id);

-- Alerts waiting to be sent, and a short history of those sent or given up on. They are
-- written in the same transaction as the events that cause them, so none is lost or doubled.
CREATE TABLE alert_deliveries (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    channel_id   BIGINT NOT NULL REFERENCES alert_channels (id) ON DELETE CASCADE,
    rule_id      BIGINT REFERENCES alert_rules (id) ON DELETE SET NULL,
    issue_id     BIGINT NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    reason       TEXT NOT NULL,
    status       TEXT NOT NULL,
    attempts     INTEGER NOT NULL DEFAULT 0,
    available_at BIGINT NOT NULL,
    claimed_by   TEXT,
    last_error   TEXT,
    created_at   BIGINT NOT NULL,
    finished_at  BIGINT
);
CREATE INDEX alert_deliveries_pending ON alert_deliveries (available_at) WHERE status = 'pending';
CREATE INDEX alert_deliveries_channel_id ON alert_deliveries (channel_id, id);
CREATE INDEX alert_deliveries_rule_id ON alert_deliveries (rule_id);
CREATE INDEX alert_deliveries_issue_id ON alert_deliveries (issue_id);
CREATE INDEX alert_deliveries_finished_at ON alert_deliveries (finished_at);

-- +goose Down
DROP TABLE alert_deliveries;
DROP TABLE alert_rule_channels;
DROP TABLE alert_rules;
DROP TABLE alert_channels;
