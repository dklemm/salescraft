-- Agents and their API tokens (docs/SPEC.md §2, §3.13 R-3.13.3 to R-3.13.6, §4.5; docs/proposals/agents.md
-- §3.2): package server/internal/agent. An agent is a principal of the workspace that the team's own AI
-- agent authenticates as. It always acts with the member role (so no role column), in all business
-- lines or a chosen set, under its autonomy policy: the defaults of command/policy.go, and the
-- overrides kept here.

-- +goose Up

CREATE TABLE agents (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    name            text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND char_length(name) <= 100),
    description     text        NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
    -- A flag, not a list, so it covers lines created later; otherwise agent_lines holds the chosen set.
    all_lines       boolean     NOT NULL,
    -- A deactivated agent's tokens authenticate nothing until it is reactivated.
    status          text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'deactivated')),
    created_by_kind text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id   uuid,
    version         bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id)
);
-- Names are unique within a workspace, whatever their case.
CREATE UNIQUE INDEX agents_name ON agents (workspace_id, lower(name));
CALL app_enable_tenant_rls('agents');
GRANT SELECT, INSERT, UPDATE ON agents TO crm_app;

-- The chosen business lines of an agent without all_lines, like membership_lines.
CREATE TABLE agent_lines (
    workspace_id     uuid NOT NULL REFERENCES workspaces (id),
    agent_id         uuid NOT NULL,
    business_line_id uuid NOT NULL,
    PRIMARY KEY (workspace_id, agent_id, business_line_id),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id)
);
CREATE INDEX agent_lines_line ON agent_lines (workspace_id, business_line_id);
CALL app_enable_tenant_rls('agent_lines');
GRANT SELECT, INSERT, DELETE ON agent_lines TO crm_app;

-- An agent's overrides of the default policies (R-3.13.2), by command or query name: only those that
-- differ; removing one returns to the default. command/policy.go decides which names exist and that a
-- read is never proposed (agent.set_policy checks both).
CREATE TABLE agent_policies (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    agent_id     uuid NOT NULL,
    command      text NOT NULL CHECK (command ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$' AND char_length(command) <= 100),
    policy       text NOT NULL CHECK (policy IN ('auto', 'propose', 'deny')),
    PRIMARY KEY (workspace_id, agent_id, command),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id)
);
CALL app_enable_tenant_rls('agent_policies');
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_policies TO crm_app;

-- An agent's API tokens (R-3.13.5). The token is shown once, when created; this table keeps only its
-- SHA-256 and its last 4 characters, so a copy of the database authenticates nothing. Every token
-- expires (docs/assumptions/agents.md#a8). A token is revoked, never deleted, so the events it wrote
-- keep naming its agent.
CREATE TABLE agent_tokens (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    agent_id        uuid        NOT NULL,
    name            text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND char_length(name) <= 100),
    -- crm:read always, crm:write besides it for a token that runs commands.
    scopes          text[]      NOT NULL CHECK (
        scopes IN (ARRAY['crm:read'], ARRAY['crm:read', 'crm:write'])
    ),
    -- The SHA-256 of the token's text (crm_at_ and 43 base64url characters): all that verifies it.
    token_hash      bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    token_hint      text        NOT NULL CHECK (token_hint ~ '^[A-Za-z0-9_-]{4}$'),
    created_by_kind text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id   uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    expires_at      timestamptz NOT NULL CHECK (expires_at > created_at),
    revoked_at      timestamptz,
    -- Written at most every 5 minutes.
    last_used_at    timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id)
);
CREATE INDEX agent_tokens_agent ON agent_tokens (workspace_id, agent_id, created_at);
CALL app_enable_tenant_rls('agent_tokens');
GRANT SELECT, INSERT, UPDATE (revoked_at, last_used_at) ON agent_tokens TO crm_app;
