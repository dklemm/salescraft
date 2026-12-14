-- Users, business lines, memberships and their access per business line (docs/SPEC.md §2, §3.1, §4.4).

-- +goose Up

-- Workspaces are renamed by a command (workspace.rename), so they carry a version like every record a
-- command changes (optimistic concurrency, §3.12).
ALTER TABLE workspaces ADD COLUMN version bigint NOT NULL DEFAULT 1 CHECK (version >= 1);

-- The supported locales (CLAUDE.md "Locales"), defined once: workspaces.default_locale and
-- users.locale both use this domain, so adding a locale is one ALTER DOMAIN and the two never differ.
CREATE DOMAIN app_locale AS text
    CHECK (VALUE IN ('en-US', 'en-GB', 'de-CH', 'de-DE', 'fr', 'es', 'it', 'sv', 'fi', 'nb', 'nl', 'da'));
ALTER TABLE workspaces DROP CONSTRAINT workspaces_default_locale_check;
ALTER TABLE workspaces ALTER COLUMN default_locale TYPE app_locale;

-- Users are global: a person belongs to workspaces through memberships. The email is the sign-in
-- name, stored lower-cased (the queries lower-case what they are given, so Postgres alone decides what
-- lower case is). password_hash is NULL until the user sets a password.
CREATE TABLE users (
    id            uuid        PRIMARY KEY CHECK (uuid_extract_version(id) = 7),
    email         text        NOT NULL UNIQUE
        CHECK (email = lower(email) AND email = btrim(email) AND length(email) BETWEEN 3 AND 254),
    name          text        NOT NULL DEFAULT '' CHECK (length(name) <= 200),
    password_hash text,
    locale        app_locale  NOT NULL DEFAULT 'en-US',
    created_at    timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, UPDATE ON users TO crm_app;

-- Business lines, minimal here: the CRM core adds colour, currency and products (§3.2). Names are
-- unique within a workspace, whatever their case.
CREATE TABLE business_lines (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    name         text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    version      bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id)
);
CREATE UNIQUE INDEX business_lines_name ON business_lines (workspace_id, lower(name));
CALL app_enable_tenant_rls('business_lines');
GRANT SELECT, INSERT, UPDATE ON business_lines TO crm_app;

-- A user's membership of a workspace: the role, and the access per business line. all_lines is a flag,
-- not a list, so it covers lines created later; otherwise membership_lines holds the chosen set.
-- Owners and admins always have all lines (§2).
CREATE TABLE memberships (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    user_id      uuid        NOT NULL REFERENCES users (id),
    role         text        NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    all_lines    boolean     NOT NULL,
    version      bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    UNIQUE (workspace_id, user_id),
    CONSTRAINT memberships_owners_and_admins_have_all_lines CHECK (role = 'member' OR all_lines)
);
CREATE INDEX memberships_user ON memberships (user_id);
CALL app_enable_tenant_rls('memberships');
GRANT SELECT, INSERT, UPDATE, DELETE ON memberships TO crm_app;

-- The chosen business lines of a membership without all_lines.
CREATE TABLE membership_lines (
    workspace_id     uuid NOT NULL REFERENCES workspaces (id),
    membership_id    uuid NOT NULL,
    business_line_id uuid NOT NULL,
    PRIMARY KEY (workspace_id, membership_id, business_line_id),
    FOREIGN KEY (workspace_id, membership_id) REFERENCES memberships (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id)
);
CREATE INDEX membership_lines_line ON membership_lines (workspace_id, business_line_id);
CALL app_enable_tenant_rls('membership_lines');
GRANT SELECT, INSERT, DELETE ON membership_lines TO crm_app;
