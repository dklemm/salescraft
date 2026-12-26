---
title: Run on a managed Postgres (the query tool can be switched off)
status: built                # proposal | accepted | building | built | dropped
date: 2026-12-20
area: [operations, agents/analysis]
decisions: [docs/decisions/2026-12-20-the-query-tool-can-be-switched-off-for-a-postgres-without-a-.md, docs/decisions/2026-12-20-migration-28-is-edited-in-place-to-read-the-query-tool-setti.md] # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

Daniel Klemm, 2026-12-20, wants to run SalesCraft on a Postgres he already pays for (a Supabase
project) instead of a Postgres of its own: "could we use supabase? I don't want to have another
project. I need to keep hosting costs low". It must stay general: "I'd like to keep it opensource (not
tied to my deployment)". He accepted building it in a fork: "yes, create the fork and build the
setting". The product owner (Wille Faler) has not seen it; the questions in §Q are his when this is
offered upstream.

## Summary

- A new setting, `CRM_QUERY_TOOL`, `on` (the default) or `off`.
- `on` changes nothing: migration 28 still refuses a database whose query role is not safe.
- `off` is for a Postgres without a superuser (Supabase, RDS, Cloud SQL, Neon): migration 28 does not
  refuse, and the query tool does not exist: no `GET /v1/analysis/query`, no MCP tool `query`.
- Everything else works as before, the other analysis tools included.
- `deploy/README.md` gains a section on a managed Postgres: the roles and the database to create, and
  the setting.
- Small: one condition in a migration, one setting, one query left out, tests, docs. One task.

## Assumptions

- **What the query tool answers when it is off** (Q1): built as absent.
- **Whether `analysis_schema` stays when the query tool is off** (Q2): built as staying.

## Purpose fit

Section 0's users "run it themselves or on an instance someone runs for several teams", and the
non-goal on a built-in LLM names the aim to keep "hosting cheap". A team that already has a managed
Postgres runs SalesCraft without a second database server. It crosses no non-goal. It does weaken one
success measure for the deployments that choose it: "every action available in the UI is available to
agents" is untouched (the query tool has no UI, docs/assumptions/agents.md#a12), but agents there lose
the ad-hoc SQL of R-3.13.10 and keep the fixed analysis tools.

## 1. Current state

- The query tool reads as the role `crm_query`. It is safe only once a superuser has taken
  `set_config`, the advisory-lock functions, `pg_notify` and `setseed` from `PUBLIC`
  (`server/internal/store/analytics.go`, `SessionFunctionsSQL`;
  docs/decisions/2026-12-16-the-query-tool-s-session-functions-are-revoked-by-the-deploy.md).
- Migration 28 refuses a database where that was not done (`server/migrations/00028_analytics.sql`,
  the `DO` block after `app_query_role_problem`), so `crmd` does not start.
- A managed Postgres gives its customers no superuser. Tried on 2026-12-20 on Postgres 17 with an
  administrator that is `NOSUPERUSER CREATEDB CREATEROLE BYPASSRLS`, as Supabase's `postgres` is:
  db-init's `REVOKE` only warns ("no privileges could be revoked"), and migration 28 fails with "role
  crm_query may execute pg_advisory_lock(bigint): a superuser must revoke it from PUBLIC". Migrations 1
  to 27 applied.
- db-init also sets `NOSUPERUSER` and `NOREPLICATION` on the roles (`deploy/compose.yml`), which only
  a superuser may write, even though they are the default.

## 2. Requirements and sources

- Only a superuser may change the `SUPERUSER` attribute of a role, and privileges on a function can be
  revoked only by its owner or a superuser; the `pg_catalog` functions belong to the bootstrap
  superuser. Source: PostgreSQL documentation, `ALTER ROLE` and `REVOKE` **(verify)**; both seen in
  the trial above.
- Supabase's `postgres` role is not a superuser. Source: seen on a Supabase project on 2026-12-20
  (`rolsuper` false, `rolcreatedb`, `rolcreaterole` and `rolbypassrls` true) **(verify for other
  providers)**.

## 3. Design

- **Configuration:** `CRM_QUERY_TOOL` in `server/internal/config`: unset or `on` is on, `off` is off,
  anything else is a configuration error. Logged with the rest of the configuration. `crmd admin
  migrate` reads it too.
- **Migration:** `store.Migrate` takes the choice. For off it sets the session setting
  `crm.query_tool` to `off` on its connections, after connecting (not in the startup packet, which
  connection poolers refuse for names they don't know) *(convention)*. Migration 28's refusal gains
  one condition: it is skipped when that setting is `off`. Everything else in the migration runs: the
  views, the grants and `app_query_role_problem` exist either way, so switching the tool on later needs
  no migration.
- **The tool:** with off, `app.Queries` leaves the query `query` out, so REST has no route for it and
  MCP no tool. The OpenAPI document still describes it: the document is the API of the default
  configuration, as it is for product ingest.
- **Switching on later:** nothing new. `store.ReadAnalytics` already refuses every query on an unsafe
  role (`ErrQueryRoleUnsafe`), so a deployment that turns the tool on without a superuser's
  preparation gets R-3.13.10's 500, not an open door.
- **Deployment docs:** `deploy/README.md`, "On a managed Postgres": the SQL for the three roles and
  the database without the superuser-only words, the two URLs, and `CRM_QUERY_TOOL=off`.
  `deploy/compose.yml` passes the variable through (default on); `deploy/.env.example` names it.
- No data model change, no UI, no translations.

## 4. Options considered

- **A setting that skips the refusal and removes the tool** (chosen). The earlier decision turned
  down "checking at run time only, migrating an unprepared database" because "the query tool would
  then fail on every call of a deployment that looks healthy". That reason does not hold here: the
  operator has said the tool is off, and it is absent, not failing.
- **Detect the missing superuser and switch the tool off by itself:** turned down. A deployment whose
  db-init failed would lose the tool silently; today it fails loudly at the migration.
- **Keep the tool and make it safe without a superuser:** no way found. The earlier decision already
  turned down a shadowing schema; a SQL parser that rejects the functions by name would be a denylist
  over caller-written SQL, which is the kind of guard R-3.13.10 avoids by using a role.
- **Move the refusal out of migration 28 into a check at start:** one mechanism instead of two, but it
  changes what existing tests pin and what the earlier decision chose, for no gain to the request.

## 5. Tests and verification

- Config: the setting's values, default and error (table test).
- Store, against a real Postgres (testutil): a database prepared without the superuser's revoke
  migrates with the tool off and still refuses with it on; `ReadAnalytics` there answers
  `ErrQueryRoleUnsafe`.
- App and MCP: with the tool off, `GET /v1/analysis/query` is 404 and `tools/list` has no `query`; the
  other analysis tools answer.
- Deploy: `crmd admin migrate` with and without the setting on an unprepared database (test). The
  README's managed-Postgres SQL was run by hand on 2026-12-20 as a non-superuser administrator on
  Postgres 17, followed by `crmd admin migrate` (refused with the tool on, applied with it off) and
  `crmd serve` (ready). No automated test runs that SQL: the test cluster's roles are shared.
- The gate.

## 6. Build steps

| # | Step | Estimate |
|---|---|---|
| 1 | The setting, the migration's condition, the query left out, deploy docs, spec and decision | half a day |

## Q. Questions for the user

1. **What does the query tool answer when it is off?** Options: (a) it is absent: REST 404, no MCP
   tool, as A11 lists only the tools an agent could run *(recommended, built)*; (b) it stays and
   refuses with 403 `query_tool_off`, so an agent reads why.
2. **Does `analysis_schema` stay when the query tool is off?** Options: (a) yes: it only describes
   the views and is safe *(recommended, built)*; (b) no: it describes what cannot be queried.

## Q-a. Answers

- 2026-12-20, Daniel Klemm, on building it in his fork with the recommendations: "yes, create the fork
  and build the setting". Q1 and Q2 are built on the recommendation and listed in
  docs/assumptions/managed-postgres.md for the product owner.

## Built

- The setting is a session setting set after connecting, not a startup parameter *(convention)*.
- Migration 28 edited in place, one condition *(convention)*.
- §5's deploy test became a test of `crmd admin migrate` plus a run by hand of the README's SQL (see §5).
- Open for the product owner: docs/assumptions/managed-postgres.md (2).
