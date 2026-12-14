---
title: 'Database roles and the RLS convention: crm_app created by the deployment, owner URL for migrations, NULL-safe workspace setting'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [tenancy, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["4.4", "4.6"]  # the docs/SPEC.md section(s)
tests: [server/internal/store/tenant_test.go, server/internal/store/isolation_test.go, server/internal/store/migrations_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/02          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/02: two database roles, the migration owner and the app role `crm_app` (no BYPASSRLS,
not table owner), the app connecting as `crm_app`, migrations run on `crmd serve` start and by `crmd admin
migrate`, and a standard RLS policy on `current_setting('app.workspace_id')`.

## Decision

- **Two connection URLs.** `CRM_DATABASE_URL` is the app role's (`crm_app`); the new
  `CRM_DATABASE_OWNER_URL` is the migration owner's, used only to migrate. `crmd admin migrate` reads
  only the owner URL.
- **The deployment creates `crm_app`** (LOGIN, NOSUPERUSER, NOBYPASSRLS, with its password) before the
  first migration. Migration 1 checks that it exists and is held to RLS, and fails otherwise; it never
  creates roles, so the owner needs no CREATEROLE. `store.Open` refuses to run when the connected role
  is not `crm_app`, is a superuser, has BYPASSRLS, or owns a table, or is a member (`pg_has_role(...,
  'MEMBER')`: directly or not, whatever the grant's INHERIT and SET options) of a role that is or does
  one of these, since it could `SET ROLE` to it (review finding server-tenancy-auth#1). Migration 1
  likewise refuses a `crm_app` that is or belongs to a superuser or BYPASSRLS role, or belongs to the
  migration owner. Migration 1 was changed in place: it had not been committed or applied anywhere.
- **The owner owns the database** (so it can revoke `CREATE` on schema `public` from PUBLIC and grant
  `USAGE` to `crm_app`); each table grants `crm_app` only the privileges it needs.
- **`app_current_workspace()`** returns `nullif(current_setting('app.workspace_id', true), '')::uuid`:
  unset or empty (a custom setting reads `''` after the transaction that set it ends) gives NULL, so no
  row matches and every insert fails the policy. Fail closed, never an error about a missing setting.
- **`app_enable_tenant_rls(table, key_column default 'workspace_id')`** applies ENABLE, FORCE and the one
  policy `tenant_isolation` (`USING` and `WITH CHECK` `key = app_current_workspace()`) to a table, so
  every tenant table gets exactly the same policy. `workspaces` uses key `id`.
- **`store.WithTenant` sets the workspace with `set_config('app.workspace_id', $1, true)`**, the bound-
  parameter form of `SET LOCAL`. `WithGlobal` sets it to `''` explicitly, so it sees no tenant rows.
- Workspace ids must be UUIDv7 (`CHECK (uuid_extract_version(id) = 7)`, Postgres 17+).

## Alternatives turned down

- **One owner URL and `SET ROLE crm_app` per connection:** any SQL running in the app could `RESET ROLE`
  back to the owner, which owns the tables and can disable RLS.
- **Migration 1 creates `crm_app`:** the owner would need CREATEROLE (it could then create a BYPASSRLS
  role), and the role's password would have to reach the migration somehow.
- **crmd sets `crm_app`'s password from `CRM_DATABASE_URL`:** turnkey, but crmd would manage cluster
  roles with a privileged account at every start.
- **`current_setting('app.workspace_id')` without `missing_ok`, cast directly:** errors when the setting
  was never set and fails the cast on `''` after a previous transaction; an error is safe but turns
  "no workspace" into a confusing failure instead of "no rows".
- **A policy per table written out by hand:** easy to get subtly different; the procedure and the
  catalog test (`TestEveryTenantTableHasTheStandardPolicy`) keep them identical.
