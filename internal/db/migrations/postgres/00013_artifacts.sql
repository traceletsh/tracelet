-- +goose Up
-- Uploaded files such as source maps, stored once per organization by content. The bytes are
-- in blob_data or in S3, under orgs/<organization_id>/files/<sha256>.
CREATE TABLE blobs (
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    sha256          TEXT NOT NULL,
    size            BIGINT NOT NULL,
    stored_size     BIGINT NOT NULL,
    created_at      BIGINT NOT NULL,
    PRIMARY KEY (organization_id, sha256)
);

-- The bytes of files and upload chunks when the database is the storage backend, by key.
CREATE TABLE blob_data (
    key  TEXT PRIMARY KEY,
    data BYTEA NOT NULL
);

-- Parts of an upload that arrived but are not yet assembled into a bundle. They are kept per
-- organization so that asking which are missing tells nothing about other organizations.
CREATE TABLE upload_chunks (
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    checksum        TEXT NOT NULL,
    size            BIGINT NOT NULL,
    created_at      BIGINT NOT NULL,
    PRIMARY KEY (organization_id, checksum)
);
CREATE INDEX upload_chunks_created_at ON upload_chunks (created_at);

-- One upload of built files and their source maps, for one or more projects.
CREATE TABLE artifact_bundles (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id BIGINT NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    checksum        TEXT NOT NULL,
    bundle_id       TEXT,
    release         TEXT NOT NULL,
    dist            TEXT NOT NULL,
    file_count      BIGINT NOT NULL,
    size            BIGINT NOT NULL,
    token_id        BIGINT REFERENCES api_tokens (id) ON DELETE SET NULL,
    created_at      BIGINT NOT NULL,
    last_used_at    BIGINT,
    UNIQUE (organization_id, checksum)
);
CREATE INDEX artifact_bundles_release ON artifact_bundles (organization_id, release, dist);
CREATE INDEX artifact_bundles_token_id ON artifact_bundles (token_id);

CREATE TABLE artifact_bundle_projects (
    bundle_id  BIGINT NOT NULL REFERENCES artifact_bundles (id) ON DELETE CASCADE,
    project_id BIGINT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    PRIMARY KEY (bundle_id, project_id)
);
CREATE INDEX artifact_bundle_projects_project_id ON artifact_bundle_projects (project_id);

-- The files of a bundle, found by debug ID or by URL. url is as the bundle gives it, such as
-- ~/assets/app.js; sourcemap is the map a minified file names, relative to it.
CREATE TABLE artifact_files (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    bundle_id       BIGINT NOT NULL REFERENCES artifact_bundles (id) ON DELETE CASCADE,
    path            TEXT NOT NULL,
    url             TEXT NOT NULL,
    type            TEXT NOT NULL,
    debug_id        TEXT,
    sourcemap       TEXT,
    organization_id BIGINT NOT NULL,
    sha256          TEXT NOT NULL,
    size            BIGINT NOT NULL,
    FOREIGN KEY (organization_id, sha256) REFERENCES blobs (organization_id, sha256)
);
CREATE INDEX artifact_files_bundle_id ON artifact_files (bundle_id);
CREATE INDEX artifact_files_debug_id ON artifact_files (debug_id, type) WHERE debug_id IS NOT NULL;
CREATE INDEX artifact_files_url ON artifact_files (url);
CREATE INDEX artifact_files_blob ON artifact_files (organization_id, sha256);

-- +goose Down
DROP TABLE artifact_files;
DROP TABLE artifact_bundle_projects;
DROP TABLE artifact_bundles;
DROP TABLE upload_chunks;
DROP TABLE blob_data;
DROP TABLE blobs;
