-- +goose Up
-- Files no bundle uses are deleted a while after the janitor finds them unused, so an upload
-- of the same file in the meantime keeps them. deleting marks those whose bytes are being
-- deleted: an upload must store such a file again, once the row is gone.
ALTER TABLE blobs ADD COLUMN unused_since BIGINT;
ALTER TABLE blobs ADD COLUMN deleting BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE blobs DROP COLUMN deleting;
ALTER TABLE blobs DROP COLUMN unused_since;
