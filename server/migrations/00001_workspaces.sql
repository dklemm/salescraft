-- The tenancy foundation (docs/SPEC.md §4.4): the app role's preconditions, the row-level security
-- convention every tenant table follows, and the workspaces table.

-- +goose Up

-- The app connects as crm_app, which the deployment creates before the first migration (it is a
-- cluster-wide role with a password, so migrations do not create it). It must be subject to row-level
-- security: no superuser, no BYPASSRLS, and no member of a role that is either or of the owner.
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'crm_app') THEN
        RAISE EXCEPTION 'role crm_app does not exist: create it (LOGIN NOSUPERUSER NOBYPASSRLS) before migrating';
    END IF;
    -- MEMBER: the role itself and every role it belongs to, directly or not, whatever the grant's
    -- INHERIT and SET options (it could SET ROLE to one of them).
    IF EXISTS (SELECT FROM pg_roles m WHERE pg_has_role('crm_app', m.oid, 'MEMBER') AND (m.rolsuper OR m.rolbypassrls)) THEN
        RAISE EXCEPTION 'role crm_app must not be, nor be a member of, a superuser or a role that bypasses row-level security';
    END IF;
    -- The owner owns the tables and could disable row-level security on them.
    IF pg_has_role('crm_app', current_user, 'MEMBER') THEN
        RAISE EXCEPTION 'role crm_app must not be a member of the migration owner %', current_user;
    END IF;
END
$$;
-- +goose StatementEnd

-- Only the owner creates objects; the app role uses what it is granted, table by table.
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO crm_app;

-- The workspace of the current transaction, set by store.WithTenant with SET LOCAL. NULL when unset
-- or empty (a setting once used in a session reads '' afterwards), so nothing matches it: tenant
-- tables then show no rows and accept no writes.
CREATE FUNCTION app_current_workspace() RETURNS uuid
    LANGUAGE sql STABLE PARALLEL SAFE
    RETURN nullif(current_setting('app.workspace_id', true), '')::uuid;

-- The standard row-level security of a tenant table: ENABLE and FORCE (so the owner is subject to it
-- too) and the policy tenant_isolation, which shows and accepts only the current workspace's rows.
-- key_column is workspace_id on every tenant table except workspaces itself (id).
-- +goose StatementBegin
CREATE PROCEDURE app_enable_tenant_rls(tbl regclass, key_column name DEFAULT 'workspace_id')
    LANGUAGE plpgsql
AS $$
BEGIN
    EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', tbl);
    EXECUTE format(
        'CREATE POLICY tenant_isolation ON %s USING (%I = app_current_workspace()) WITH CHECK (%I = app_current_workspace())',
        tbl, key_column, key_column);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON PROCEDURE app_enable_tenant_rls(regclass, name) FROM PUBLIC;

CREATE TABLE workspaces (
    id             uuid PRIMARY KEY CHECK (uuid_extract_version(id) = 7),
    slug           text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    name           text NOT NULL CHECK (btrim(name) <> ''),
    default_locale text NOT NULL DEFAULT 'en-US'
        CHECK (default_locale IN ('en-US', 'en-GB', 'de-CH', 'de-DE', 'fr', 'es', 'it', 'sv', 'fi', 'nb', 'nl', 'da')),
    created_at     timestamptz NOT NULL DEFAULT now()
);
CALL app_enable_tenant_rls('workspaces', 'id');
GRANT SELECT, INSERT, UPDATE ON workspaces TO crm_app;
