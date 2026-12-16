-- CSV imports (docs/SPEC.md R-3.9.7 to R-3.9.11; docs/proposals/inbound.md §3 "CSV import"): package
-- server/internal/csvimport, commands import.upload, import.run and import.discard. An import holds the
-- uploaded file until it runs, is discarded or expires (7 days), whichever comes first: then its content
-- is gone, and only what the run found (counts, and per-row errors without values) stays. The file is
-- never in the event log, which cannot be erased (§3.15): upload's event records its name, size and
-- SHA-256 only.

-- +goose Up

CREATE TABLE imports (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    kind             text        NOT NULL CHECK (kind IN ('people', 'organisations', 'leads')),
    -- The line the import's relationships and leads are of: required for leads, optional otherwise.
    business_line_id uuid,
    file_name        text        NOT NULL CHECK (btrim(file_name) <> '' AND file_name = btrim(file_name) AND length(file_name) <= 255),
    -- The file as uploaded (at most 5 MiB), until the import runs, is discarded or expires.
    content          bytea       CHECK (octet_length(content) BETWEEN 1 AND 5242880),
    content_sha256   bytea       NOT NULL CHECK (length(content_sha256) = 32),
    size_bytes       integer     NOT NULL CHECK (size_bytes BETWEEN 1 AND 5242880),
    -- What Sniff found: the text encoding, the delimiter, the header row and the number of data rows.
    encoding         text        NOT NULL CHECK (encoding IN ('utf-8', 'windows-1252', 'utf-16')),
    delimiter        text        NOT NULL CHECK (delimiter IN (',', ';', E'\t')),
    header           text[]      NOT NULL CHECK (cardinality(header) BETWEEN 1 AND 200),
    row_count        integer     NOT NULL CHECK (row_count BETWEEN 0 AND 10000),
    status           text        NOT NULL DEFAULT 'uploaded' CHECK (status IN ('uploaded', 'done', 'discarded', 'expired')),
    -- What the run did: counts and per-row errors (row, column, code), never a value of the file.
    result           jsonb       CHECK (jsonb_typeof(result) = 'object'),
    created_by_kind  text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id    uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id),
    CONSTRAINT imports_leads_line CHECK (kind <> 'leads' OR business_line_id IS NOT NULL),
    CONSTRAINT imports_content CHECK ((status = 'uploaded') = (content IS NOT NULL)),
    CONSTRAINT imports_result CHECK ((status = 'done') = (result IS NOT NULL))
);
-- The list: a workspace's imports, newest first.
CREATE INDEX imports_created ON imports (workspace_id, created_at DESC, id DESC);
-- The lazy expiry: the uploads still holding their content, by when they expire.
CREATE INDEX imports_expiring ON imports (workspace_id, expires_at) WHERE status = 'uploaded';
CALL app_enable_tenant_rls('imports');
-- The app role changes what a run, a discard and the expiry change, never what was uploaded.
GRANT SELECT, INSERT, UPDATE (content, status, result, updated_at, version) ON imports TO crm_app;
