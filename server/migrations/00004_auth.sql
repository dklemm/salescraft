-- Sign-in (docs/SPEC.md §4.5): the workspace directory that resolves a request's host, sessions,
-- invites carrying a role and line access, and the one-time links that set or reset a password.

-- +goose Up

-- The workspace directory: slug → workspace, readable without a workspace, so a request's host can be
-- resolved before anything is known about it (workspaces itself is a tenant table: without a workspace
-- it shows no rows). Global, holding nothing but the slug and the id. Only the trigger below writes it,
-- so it always matches workspaces; the app role may only read it.
CREATE TABLE workspace_slugs (
    slug         text PRIMARY KEY,
    workspace_id uuid NOT NULL UNIQUE REFERENCES workspaces (id)
);
GRANT SELECT ON workspace_slugs TO crm_app;

-- Runs as the owner (SECURITY DEFINER) so that the app role, which may not write the directory itself,
-- keeps it current by creating or renaming workspaces.
-- +goose StatementBegin
CREATE FUNCTION app_workspace_slugs_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        DELETE FROM workspace_slugs WHERE workspace_id = OLD.id;
    END IF;
    INSERT INTO workspace_slugs (slug, workspace_id) VALUES (NEW.slug, NEW.id);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_workspace_slugs_sync() FROM PUBLIC;
CREATE TRIGGER workspace_slugs_sync AFTER INSERT OR UPDATE OF slug ON workspaces
    FOR EACH ROW EXECUTE FUNCTION app_workspace_slugs_sync();

-- The workspaces that exist already. Row-level security holds the owner too (FORCE), so it is lifted
-- for this one statement, inside the migration's transaction.
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspace_slugs (slug, workspace_id) SELECT slug, id FROM workspaces;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;

-- Sessions are global: the token's SHA-256 is looked up together with the workspace of the request's
-- host, so a session of workspace A is never valid on B; a password reset revokes a user's sessions in
-- every workspace. The token itself is never stored. expires_at slides: last_seen + 30 days.
CREATE TABLE sessions (
    id           uuid        PRIMARY KEY CHECK (uuid_extract_version(id) = 7),
    token_hash   bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    user_id      uuid        NOT NULL REFERENCES users (id),
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    created_at   timestamptz NOT NULL,
    last_seen    timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL CONSTRAINT sessions_expires_at_check CHECK (expires_at > last_seen)
);
CREATE INDEX sessions_user ON sessions (user_id);
GRANT SELECT, INSERT, UPDATE, DELETE ON sessions TO crm_app;

-- The rules for an email and a role, defined once (as 00003 did for the locales with app_locale): users
-- and invites check their emails, memberships and invites their roles and line access, with the same
-- functions under each table's own constraint names, so an invite never holds a value that accepting
-- it could not store in the user or the membership. Changing a rule is one CREATE OR REPLACE FUNCTION.
CREATE FUNCTION app_email_ok(email text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN email = lower(email) AND email = btrim(email) AND length(email) BETWEEN 3 AND 254;
CREATE FUNCTION app_role_ok(role text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN role IN ('owner', 'admin', 'member');
-- Owners and admins always have all lines (docs/SPEC.md §2).
CREATE FUNCTION app_role_lines_ok(role text, all_lines boolean) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN role = 'member' OR all_lines;
ALTER TABLE users
    DROP CONSTRAINT users_email_check,
    ADD CONSTRAINT users_email_check CHECK (app_email_ok(email));
ALTER TABLE memberships
    DROP CONSTRAINT memberships_role_check,
    ADD CONSTRAINT memberships_role_check CHECK (app_role_ok(role)),
    DROP CONSTRAINT memberships_owners_and_admins_have_all_lines,
    ADD CONSTRAINT memberships_owners_and_admins_have_all_lines CHECK (app_role_lines_ok(role, all_lines));

-- Invites: the role and the line access the membership created on acceptance gets, exactly. The token
-- is stored hashed; an invite is accepted or revoked once and expires after 7 days.
CREATE TABLE invites (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    email        text        NOT NULL CONSTRAINT invites_email_check CHECK (app_email_ok(email)),
    role         text        NOT NULL CONSTRAINT invites_role_check CHECK (app_role_ok(role)),
    all_lines    boolean     NOT NULL,
    token_hash   bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    invited_by   uuid        NOT NULL,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL CHECK (expires_at > created_at),
    accepted_at  timestamptz,
    accepted_by  uuid REFERENCES users (id),
    revoked_at   timestamptz,
    PRIMARY KEY (workspace_id, id),
    CONSTRAINT invites_owners_and_admins_have_all_lines CHECK (app_role_lines_ok(role, all_lines)),
    CONSTRAINT invites_accepted_or_revoked CHECK (accepted_at IS NULL OR revoked_at IS NULL),
    CONSTRAINT invites_accepted_by CHECK ((accepted_at IS NULL) = (accepted_by IS NULL))
);
CALL app_enable_tenant_rls('invites');
GRANT SELECT, INSERT, UPDATE ON invites TO crm_app;

-- The chosen business lines of an invite without all_lines.
CREATE TABLE invite_lines (
    workspace_id     uuid NOT NULL REFERENCES workspaces (id),
    invite_id        uuid NOT NULL,
    business_line_id uuid NOT NULL,
    PRIMARY KEY (workspace_id, invite_id, business_line_id),
    FOREIGN KEY (workspace_id, invite_id) REFERENCES invites (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id)
);
CALL app_enable_tenant_rls('invite_lines');
GRANT SELECT, INSERT ON invite_lines TO crm_app;

-- Counts the user's password changes. A one-time password link records the count it was issued at
-- and works only while the count is unchanged, so a password change, by any link or by accepting an
-- invite, in any workspace, ends every link issued before it (OWASP Forgot Password Cheat Sheet).
ALTER TABLE users ADD COLUMN password_version integer NOT NULL DEFAULT 0 CHECK (password_version >= 0);

-- One-time links to set a password: 'reset' (requested by the user, 1 hour) or 'set' (the first
-- owner's, printed by crmd admin create-workspace). Per workspace, because the link opens that
-- workspace's host and its use is an event there. The token is stored hashed. password_version is
-- the user's at issue: the link is dead once the user's differs.
CREATE TABLE password_tokens (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    user_id      uuid        NOT NULL REFERENCES users (id),
    purpose      text        NOT NULL CHECK (purpose IN ('reset', 'set')),
    token_hash   bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL CHECK (expires_at > created_at),
    used_at      timestamptz,
    password_version integer NOT NULL,
    PRIMARY KEY (workspace_id, id)
);
CALL app_enable_tenant_rls('password_tokens');
GRANT SELECT, INSERT, UPDATE ON password_tokens TO crm_app;
