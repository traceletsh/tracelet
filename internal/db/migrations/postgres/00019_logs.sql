-- +goose Up
-- Log records, modelled on OpenTelemetry's so both Sentry and OTLP map onto them. Pattern groups
-- records with the same message: the template, else the body with numbers and IDs taken out.
CREATE TABLE logs (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id      BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    time_ns         BIGINT NOT NULL,
    severity        INTEGER NOT NULL,
    severity_text   TEXT,
    body            TEXT NOT NULL,
    template        TEXT,
    pattern         TEXT NOT NULL,
    trace_id        TEXT,
    span_id         TEXT,
    service         TEXT,
    release         TEXT,
    environment     TEXT,
    logger          TEXT,
    attributes      TEXT NOT NULL,
    source          TEXT NOT NULL,
    received_at     BIGINT NOT NULL
);
CREATE INDEX logs_project_time ON logs (project_id, time_ns);
CREATE INDEX logs_trace_id ON logs (trace_id) WHERE trace_id IS NOT NULL;
CREATE INDEX logs_project_received_at ON logs (project_id, received_at);

ALTER TABLE organizations ADD COLUMN log_retention_days INTEGER;

-- +goose Down
ALTER TABLE organizations DROP COLUMN log_retention_days;
DROP TABLE logs;
