-- +goose Up
-- Spans of traces, modelled on OpenTelemetry spans so both Sentry and OTLP map onto them.
-- A segment is the root of one service's part of a trace: a Sentry transaction, or an OTel span
-- whose parent is in another service. Resource is kept on segments only.
CREATE TABLE spans (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id      BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    trace_id        TEXT NOT NULL,
    span_id         TEXT NOT NULL,
    parent_span_id  TEXT,
    segment_id      TEXT,
    is_segment      BOOLEAN NOT NULL,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL,
    op              TEXT,
    status_code     TEXT NOT NULL,
    status_message  TEXT,
    start_ns        BIGINT NOT NULL,
    duration_ns     BIGINT NOT NULL,
    service         TEXT,
    release         TEXT,
    environment     TEXT,
    attributes      TEXT NOT NULL,
    events          TEXT,
    links           TEXT,
    resource        TEXT,
    source          TEXT NOT NULL,
    received_at     BIGINT NOT NULL,
    UNIQUE (trace_id, span_id, project_id)
);
CREATE INDEX spans_segments ON spans (project_id, start_ns) WHERE is_segment;
CREATE INDEX spans_project_received_at ON spans (project_id, received_at);

ALTER TABLE events ADD COLUMN span_id TEXT;
CREATE INDEX events_trace_id ON events (trace_id) WHERE trace_id IS NOT NULL;

ALTER TABLE organizations ADD COLUMN trace_retention_days INTEGER;

-- +goose Down
ALTER TABLE organizations DROP COLUMN trace_retention_days;
DROP INDEX events_trace_id;
ALTER TABLE events DROP COLUMN span_id;
DROP TABLE spans;
