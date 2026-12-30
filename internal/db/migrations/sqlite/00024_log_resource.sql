-- +goose Up
-- What sent the record, such as its SDK, host and runtime, as OpenTelemetry's resource says.
ALTER TABLE logs ADD COLUMN resource TEXT;

-- +goose Down
ALTER TABLE logs DROP COLUMN resource;
