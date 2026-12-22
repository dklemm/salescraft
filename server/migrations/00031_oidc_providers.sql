-- Sign-in with an OpenID Connect provider (docs/SPEC.md §2, §4.5; docs/proposals/auth.md §3.1; task
-- auth/01): each workspace signs in either with its passwords or with its one provider, never both
-- (docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md).

-- +goose Up

-- The workspace's sign-in mode. Every workspace keeps signing in with passwords until an owner switches.
ALTER TABLE workspaces
    ADD COLUMN sign_in_mode text NOT NULL DEFAULT 'password' CHECK (sign_in_mode IN ('password', 'oidc'));

-- The workspace's OpenID Connect provider: at most one. The client secret is sealed (AES-256-GCM under
-- a key derived from CRM_SESSION_KEY, the workspace id as additional data: package
-- server/internal/oidc), so a copy of the database holds no secret and a sealed one cannot be moved to
-- another workspace. Newcomers (people the provider lets in whom the CRM doesn't know yet) join as
-- members with the line access set here: all lines, or the chosen ones (none when empty).
CREATE TABLE oidc_providers (
    workspace_id         uuid        NOT NULL PRIMARY KEY REFERENCES workspaces (id),
    display_name         text        NOT NULL CHECK (display_name = btrim(display_name) AND char_length(display_name) BETWEEN 1 AND 60),
    issuer               text        NOT NULL CHECK (issuer ~ '^https://[^/?#@[:space:]]+(/[^?#[:space:]]*)?$' AND char_length(issuer) <= 2048),
    client_id            text        NOT NULL CHECK (client_id <> '' AND char_length(client_id) <= 255),
    -- The 12-byte nonce, the secret and the 16-byte tag: a secret of 512 characters (the most
    -- oidc_provider.set takes) of up to 4 bytes each seals to at most 12 + 2048 + 16 bytes.
    client_secret_sealed bytea       CHECK (octet_length(client_secret_sealed) BETWEEN 1 AND 2076),
    -- Lower case; empty: every email domain.
    allowed_domains      text[]      NOT NULL DEFAULT '{}' CHECK (
        cardinality(allowed_domains) <= 50 AND allowed_domains::text = lower(allowed_domains::text)),
    newcomer_all_lines   boolean     NOT NULL DEFAULT false,
    -- Lines of the workspace, checked by oidc_provider.set (an array has no foreign key).
    newcomer_lines       uuid[]      NOT NULL DEFAULT '{}' CHECK (
        cardinality(newcomer_lines) <= 100 AND NOT (newcomer_all_lines AND cardinality(newcomer_lines) > 0)),
    version              bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at           timestamptz NOT NULL DEFAULT now()
);
CALL app_enable_tenant_rls('oidc_providers');
GRANT SELECT, INSERT, DELETE, UPDATE (display_name, issuer, client_id, client_secret_sealed, allowed_domains,
    newcomer_all_lines, newcomer_lines, version) ON oidc_providers TO crm_app;
