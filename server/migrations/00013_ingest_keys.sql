-- Ingest keys (docs/SPEC.md §3.10; docs/proposals/inbound.md §3 "Product-led ingest"): the keys a
-- product's backend signs its events with. The signing secret is derived from the server's
-- CRM_INGEST_KEY, the key's salt, its workspace and its id (HKDF-SHA256), and never stored: this table
-- holds nothing that signs or verifies a request (docs/assumptions/inbound.md#a6). A key is revoked,
-- never deleted, so the events it signed keep naming it.

-- +goose Up

CREATE TABLE ingest_keys (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    product_id      uuid        NOT NULL,
    name            text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    salt            bytea       NOT NULL CHECK (length(salt) = 32),
    secret_hint     text        NOT NULL CHECK (secret_hint ~ '^[A-Za-z0-9_-]{4}$'),
    created_by_kind text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id   uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    revoked_at      timestamptz,
    last_used_at    timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, product_id) REFERENCES products (workspace_id, id)
);
CREATE INDEX ingest_keys_product ON ingest_keys (workspace_id, product_id, created_at);
CALL app_enable_tenant_rls('ingest_keys');
GRANT SELECT, INSERT, UPDATE (revoked_at, last_used_at) ON ingest_keys TO crm_app;
