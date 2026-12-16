---
title: 'The query tool''s session functions are revoked by the deployment''s superuser; migration 28 and every query check it'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents/analysis]      # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.4, docs/SPEC.md R-3.13.10]                     # the docs/SPEC.md section(s)
tests: [server/internal/store/role_test.go, server/internal/analysis/query_security_test.go, server/internal/testutil/postgres_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/08              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building task agents/08. docs/proposals/agents.md §3.6 says `EXECUTE` on `set_config`, the session
advisory-lock functions, `pg_notify` and other functions that change session state "is revoked from
`PUBLIC` and granted to `crm_app` only", so `crm_query` cannot change `app.workspace_id`,
`app.line_scope` or its role from inside a SELECT. Those functions belong to the bootstrap superuser:
only a superuser may revoke them, and the migration owner is no superuser (and NOCREATEROLE, on
purpose: docs/decisions/2026-12-14-database-roles-and-the-rls-convention-crm-app-created-by-the.md).
Function privileges are per database. docs/assumptions/agents.md#a57 gave this task deploy/ and
server/internal/testutil/ to create the role.

## Decision

- The superuser that prepares the database revokes them: `store.SessionFunctionsSQL`, a DO block that
  takes every `pg_catalog` function named `set_config`, `pg_notify`, `setseed` or `pg_(try_)advisory_*`
  from `PUBLIC` and grants it to `crm_app` and the database's owner (goose's migration lock is a session
  advisory lock). deploy/compose.yml's db-init runs the same text in the database `crm` at every start
  (idempotent), after creating `crm_query` NOLOGIN and granting it to `crm_app` WITH INHERIT FALSE, SET
  TRUE (`store.QueryRoleStatements`); testutil runs both for its template and for `NewEmptyDB`.
  `TestComposePreparesTheDatabase` pins db-init's copy to the constants.
- `app_query_role_problem()` (migration 28) answers why `crm_query` is not safe to read as: missing,
  able to log in, with an attribute that steps around row-level security or creates roles, a member of a
  role, not a role `crm_app` may SET ROLE to, or able to execute one of those functions (by the same
  name pattern). Migration 28 refuses a database where it answers a reason, naming the function and
  db-init; `store.ReadAnalytics` calls it before every query and refuses with `ErrQueryRoleUnsafe` (a
  500, logged once as a broken invariant), so a later grant cannot silently reopen the hole.

## Alternatives turned down

- **Revoking in migration 28:** impossible: the migration owner may not revoke privileges on functions
  it does not own.
- **Giving the migration owner superuser or CREATEROLE:** turned down by the two role decisions of
  2026-12-14; a superuser owner would also defeat `FORCE ROW LEVEL SECURITY`.
- **Checking at run time only, migrating an unprepared database:** the query tool would then fail on
  every call of a deployment that looks healthy; refusing at migration makes the missing step visible at
  the update that needs it. Both are kept: the run-time check catches a grant made afterwards.
- **A wrapper schema that shadows `set_config` on the search path:** `pg_catalog` is searched first
  whatever the path, and a qualified name reaches it anyway.

## Conventions taken during the build

- The functions are chosen by name pattern, not by signature, so overloads a later Postgres adds are
  covered; the role test lists the signatures it expects to be denied.
