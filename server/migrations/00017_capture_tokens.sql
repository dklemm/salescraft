-- Capture tokens (docs/SPEC.md §3.9; docs/proposals/inbound.md §3 "Capture"): package
-- server/internal/capture. A capture token lets another app's backend (a signup form, Zapier, a script)
-- run capture.submit into one business line, as the integration actor of the token. The token itself is
-- shown once, when created; this table keeps only its SHA-256 and its last 4 characters, so a copy of the
-- database authenticates nothing. A token is revoked, never deleted, so the events it wrote keep naming it.

-- +goose Up

CREATE TABLE capture_tokens (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id uuid        NOT NULL,
    name             text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    -- May a capture with this token open a deal instead of a lead (docs/assumptions/inbound.md#a4).
    allow_deals      boolean     NOT NULL DEFAULT false,
    -- The SHA-256 of the token's text (crmc_ and 43 base64url characters): all that verifies it.
    token_hash       bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    token_hint       text        NOT NULL CHECK (token_hint ~ '^[A-Za-z0-9_-]{4}$'),
    created_by_kind  text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id    uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    -- None: the token works until it is revoked (docs/assumptions/inbound.md#a3).
    expires_at       timestamptz,
    revoked_at       timestamptz,
    -- Written at most every 5 minutes.
    last_used_at     timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id)
);
CREATE INDEX capture_tokens_line ON capture_tokens (workspace_id, business_line_id, created_at);
CALL app_enable_tenant_rls('capture_tokens');
GRANT SELECT, INSERT, UPDATE (name, revoked_at, last_used_at) ON capture_tokens TO crm_app;
