-- The command layer's tables (docs/SPEC.md §3.12): the event log, one row per successful command, and
-- the idempotency keys that let a client retry a command without running it twice.

-- +goose Up

-- Append-only: the app role may insert and read events, never change or delete them. (Erasure under
-- the privacy commands, §3.15, will get a role of its own.) The command layer writes exactly one row
-- per command, in the command's transaction; handlers never write here.
CREATE TABLE events (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    actor_kind   text        NOT NULL CHECK (actor_kind IN ('user', 'agent', 'system')),
    actor_id     uuid        NOT NULL,
    -- The person who approved the agent's Proposal this command ran for, if it ran for one.
    approved_by  uuid,
    command      text        NOT NULL CHECK (command <> ''),
    arguments    jsonb       NOT NULL,
    entities     jsonb       NOT NULL CHECK (jsonb_typeof(entities) = 'array'),
    result       jsonb       NOT NULL,
    occurred_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id)
);
CALL app_enable_tenant_rls('events');
CREATE INDEX events_occurred_at ON events (workspace_id, occurred_at);
GRANT SELECT, INSERT ON events TO crm_app;

-- A command's result per actor and key, for 24 hours. Expired rows are ignored by lookups and deleted
-- lazily, when the workspace stores its next key.
CREATE TABLE idempotency_keys (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    actor_kind   text        NOT NULL CHECK (actor_kind IN ('user', 'agent', 'system')),
    actor_id     uuid        NOT NULL,
    key          text        NOT NULL CHECK (length(key) BETWEEN 1 AND 255),
    command      text        NOT NULL CHECK (command <> ''),
    -- SHA-256 of the command name and its input: the same key with another input is refused.
    request_hash bytea       NOT NULL CHECK (length(request_hash) = 32),
    event_id     uuid        NOT NULL,
    result       jsonb       NOT NULL,
    entities     jsonb       NOT NULL CHECK (jsonb_typeof(entities) = 'array'),
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL CHECK (expires_at > created_at),
    PRIMARY KEY (workspace_id, actor_kind, actor_id, key),
    FOREIGN KEY (workspace_id, event_id) REFERENCES events (workspace_id, id)
);
CALL app_enable_tenant_rls('idempotency_keys');
CREATE INDEX idempotency_keys_expires_at ON idempotency_keys (workspace_id, expires_at);
GRANT SELECT, INSERT, DELETE ON idempotency_keys TO crm_app;
