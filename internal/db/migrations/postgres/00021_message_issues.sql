-- +goose Up
ALTER TABLE issues DROP CONSTRAINT issues_type_check;
UPDATE issues SET type = 'message' WHERE type = 'default';
ALTER TABLE issues ADD CONSTRAINT issues_type_check CHECK (type IN ('error', 'message'));

-- +goose Down
ALTER TABLE issues DROP CONSTRAINT issues_type_check;
UPDATE issues SET type = 'default' WHERE type = 'message';
ALTER TABLE issues ADD CONSTRAINT issues_type_check CHECK (type IN ('error', 'default'));
