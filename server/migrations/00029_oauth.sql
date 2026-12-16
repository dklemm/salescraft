-- OAuth 2.1 for MCP clients (docs/SPEC.md R-3.13.12 to R-3.13.16, §4.5; docs/proposals/agents.md §3.4):
-- package server/internal/oauth. crmd is the authorisation server of each workspace's /mcp. An MCP
-- client registers (a Client ID Metadata Document, read and cached by crmd, needs no row; Dynamic
-- Client Registration makes an oauth_clients row), asks for authorisation (oauth_requests), an owner or
-- admin binds the grant to an Agent (oauth_grants) and crmd issues a single-use code (oauth_codes), which
-- the client exchanges for opaque access and refresh tokens (oauth_tokens). Codes and tokens are kept as
-- their SHA-256 only, so a copy of the database authenticates nothing.

-- +goose Up

-- Clients that registered dynamically (RFC 7591): public clients, no secret. Their client_id is the
-- row's id. A client never used within 24 hours of registering is deleted by the next registration.
CREATE TABLE oauth_clients (
    workspace_id  uuid        NOT NULL REFERENCES workspaces (id),
    id            uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    -- As the client told it: shown on the consent page marked as such, never trusted.
    client_name   text        NOT NULL CHECK (btrim(client_name) <> '' AND char_length(client_name) <= 200),
    redirect_uris text[]      NOT NULL CHECK (cardinality(redirect_uris) BETWEEN 1 AND 10),
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_used_at  timestamptz,
    PRIMARY KEY (workspace_id, id)
);
CREATE INDEX oauth_clients_unused ON oauth_clients (workspace_id, created_at) WHERE last_used_at IS NULL;
CALL app_enable_tenant_rls('oauth_clients');
GRANT SELECT, INSERT, DELETE, UPDATE (last_used_at) ON oauth_clients TO crm_app;

-- An authorisation request that passed its checks and waits for an owner's or admin's decision on the
-- consent page: 10 minutes, decided once.
CREATE TABLE oauth_requests (
    workspace_id   uuid        NOT NULL REFERENCES workspaces (id),
    id             uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    -- The URL of a metadata document, or the id of a registered client.
    client_id      text        NOT NULL CHECK (client_id <> '' AND char_length(client_id) <= 2048),
    client_kind    text        NOT NULL CHECK (client_kind IN ('metadata_document', 'registered')),
    client_name    text        NOT NULL CHECK (btrim(client_name) <> '' AND char_length(client_name) <= 200),
    redirect_uri   text        NOT NULL CHECK (redirect_uri <> '' AND char_length(redirect_uri) <= 2048),
    scopes         text[]      NOT NULL CHECK (scopes IN (ARRAY['crm:read'], ARRAY['crm:read', 'crm:write'])),
    state          text        CHECK (char_length(state) <= 1024),
    -- The PKCE challenge, S256 only: base64url of a SHA-256.
    code_challenge text        NOT NULL CHECK (code_challenge ~ '^[A-Za-z0-9_-]{43}$'),
    resource       text        NOT NULL CHECK (resource <> '' AND char_length(resource) <= 2048),
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL CHECK (expires_at > created_at),
    decided_at     timestamptz,
    PRIMARY KEY (workspace_id, id)
);
CREATE INDEX oauth_requests_expiry ON oauth_requests (workspace_id, expires_at);
CALL app_enable_tenant_rls('oauth_requests');
GRANT SELECT, INSERT, DELETE, UPDATE (decided_at) ON oauth_requests TO crm_app;

-- A client connected to an Agent by an owner or admin: its tokens act as that agent. Revoked, never
-- deleted, so the events it wrote keep naming it.
CREATE TABLE oauth_grants (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    agent_id        uuid        NOT NULL,
    client_id       text        NOT NULL CHECK (client_id <> '' AND char_length(client_id) <= 2048),
    client_kind     text        NOT NULL CHECK (client_kind IN ('metadata_document', 'registered')),
    client_name     text        NOT NULL CHECK (btrim(client_name) <> '' AND char_length(client_name) <= 200),
    redirect_uri    text        NOT NULL CHECK (redirect_uri <> '' AND char_length(redirect_uri) <= 2048),
    scopes          text[]      NOT NULL CHECK (scopes IN (ARRAY['crm:read'], ARRAY['crm:read', 'crm:write'])),
    created_by_kind text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id   uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    revoked_at      timestamptz,
    -- Written at most every 5 minutes, by the tokens' use.
    last_used_at    timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id)
);
CREATE INDEX oauth_grants_agent ON oauth_grants (workspace_id, agent_id, created_at);
CALL app_enable_tenant_rls('oauth_grants');
GRANT SELECT, INSERT, UPDATE (revoked_at, last_used_at) ON oauth_grants TO crm_app;

-- Authorisation codes: 60 seconds, single use. A code used twice revokes its grant. Issuing tokens for
-- a grant deletes its codes that expired.
CREATE TABLE oauth_codes (
    workspace_id   uuid        NOT NULL REFERENCES workspaces (id),
    id             uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    grant_id       uuid        NOT NULL,
    code_hash      bytea       NOT NULL UNIQUE CHECK (length(code_hash) = 32),
    code_challenge text        NOT NULL CHECK (code_challenge ~ '^[A-Za-z0-9_-]{43}$'),
    redirect_uri   text        NOT NULL CHECK (redirect_uri <> '' AND char_length(redirect_uri) <= 2048),
    resource       text        NOT NULL CHECK (resource <> '' AND char_length(resource) <= 2048),
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL CHECK (expires_at > created_at),
    used_at        timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, grant_id) REFERENCES oauth_grants (workspace_id, id)
);
CREATE INDEX oauth_codes_grant ON oauth_codes (workspace_id, grant_id);
CALL app_enable_tenant_rls('oauth_codes');
GRANT SELECT, INSERT, DELETE, UPDATE (used_at) ON oauth_codes TO crm_app;

-- Access tokens (crm_oa_…, 1 hour) and refresh tokens (crm_or_…, 30 days from their issue, rotated on
-- every use: the used one is marked used, and using it again revokes the grant). Issuing tokens for a
-- grant deletes its tokens that expired, so a grant in use keeps a handful of rows, not one pair per
-- hour.
CREATE TABLE oauth_tokens (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    grant_id     uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('access', 'refresh')),
    token_hash   bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    -- The audience: the workspace's /mcp the token was issued for.
    resource     text        NOT NULL CHECK (resource <> '' AND char_length(resource) <= 2048),
    -- What the token may do: the grant's scopes, or (an access token of a refresh that asked for less)
    -- fewer of them.
    scopes       text[]      NOT NULL CHECK (scopes IN (ARRAY['crm:read'], ARRAY['crm:read', 'crm:write'])),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL CHECK (expires_at > created_at),
    used_at      timestamptz,
    revoked_at   timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, grant_id) REFERENCES oauth_grants (workspace_id, id)
);
CREATE INDEX oauth_tokens_grant ON oauth_tokens (workspace_id, grant_id);
CALL app_enable_tenant_rls('oauth_tokens');
GRANT SELECT, INSERT, DELETE, UPDATE (used_at, revoked_at) ON oauth_tokens TO crm_app;
