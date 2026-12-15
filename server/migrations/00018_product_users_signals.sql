-- Product users and signals (docs/SPEC.md §3.10, R-3.10.6; docs/proposals/inbound.md §3 "Product-led
-- ingest"): package server/internal/ingest, command ingest.record. A product user is the product's own
-- id of one of its users, tied to the person it is: later events find the person by it, even after
-- their email address changes. A signal is one product event as recorded: append-only, so the app role
-- may read and insert signals, never change or delete them, apart from moving a signal to the survivor
-- of a merge of its person (person.merge; assumed 2026-12-15, not confirmed;
-- docs/assumptions/inbound.md#a95), so PQL evaluation finds it by the survivor. The event's id is unique per product, so a
-- product sending an event again is told it is a duplicate however long after.

-- +goose Up

CREATE TABLE product_users (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    product_id       uuid        NOT NULL,
    external_user_id text        NOT NULL CHECK (length(external_user_id) BETWEEN 1 AND 200),
    -- The person the product user is; moved to the survivor when that person was merged away.
    person_id        uuid        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    UNIQUE (workspace_id, product_id, external_user_id),
    FOREIGN KEY (workspace_id, product_id) REFERENCES products (workspace_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id)
);
CREATE INDEX product_users_person ON product_users (workspace_id, person_id);
CALL app_enable_tenant_rls('product_users');
GRANT SELECT, INSERT, UPDATE (person_id) ON product_users TO crm_app;

CREATE TABLE signals (
    workspace_id      uuid        NOT NULL REFERENCES workspaces (id),
    id                uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    product_id        uuid        NOT NULL,
    -- Moved to the survivor when that person is merged away.
    person_id         uuid        NOT NULL,
    lead_id           uuid        NOT NULL,
    type              text        NOT NULL CHECK (type ~ '^[a-z][a-z0-9_.]{0,63}$'),
    external_event_id text        NOT NULL CHECK (length(external_event_id) BETWEEN 1 AND 200),
    -- ingest.record refuses properties over 16 KiB written compactly with their numbers written out in
    -- full (jsonb writes 1e1000 as 1001 digits), and the \u0000 and unpaired surrogate escapes jsonb
    -- refuses. jsonb's text adds at most a space after each colon and comma, so the bound here is twice
    -- that.
    properties        jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(properties) = 'object' AND octet_length(properties::text) <= 32768),
    -- When it happened, as the product says; when the CRM recorded it.
    occurred_at       timestamptz NOT NULL,
    received_at       timestamptz NOT NULL DEFAULT now(),
    -- The key that signed the request the event came in.
    ingest_key_id     uuid        NOT NULL,
    PRIMARY KEY (workspace_id, id),
    UNIQUE (workspace_id, product_id, external_event_id),
    FOREIGN KEY (workspace_id, product_id) REFERENCES products (workspace_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, lead_id) REFERENCES leads (workspace_id, id),
    FOREIGN KEY (workspace_id, ingest_key_id) REFERENCES ingest_keys (workspace_id, id)
);
-- PQL evaluation reads a person's signals of a product by type and time.
CREATE INDEX signals_pql ON signals (workspace_id, person_id, product_id, type, occurred_at);
-- A lead's signals, newest first.
CREATE INDEX signals_lead ON signals (workspace_id, lead_id, occurred_at DESC, id DESC);
CALL app_enable_tenant_rls('signals');
GRANT SELECT, INSERT, UPDATE (person_id) ON signals TO crm_app;
