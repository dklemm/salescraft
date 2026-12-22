# Assumptions: Run on a managed Postgres (the query tool can be switched off)

Proposal: [docs/proposals/managed-postgres.md](../proposals/managed-postgres.md) · its tasks: `discipline tasks list --proposal managed-postgres`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. What does the query tool answer when it is switched off (CRM_QUERY_TOOL=off)?** — built (task managed-postgres/01 · server/internal/app/commands.go (MountCRM); docs/SPEC.md R-3.13.10)
  The proposal's Q1. Daniel Klemm accepted the recommendations in his fork; the product owner has not answered.
  - [x] it is absent: GET /v1/analysis/query is 404 and MCP lists no tool query, as A11 lists only the tools an agent could run _(recommended, built)_
  - [ ] it stays and refuses with 403 query_tool_off, so an agent reads why
  - [ ] Other:

- [ ] **A2. Does analysis_schema stay when the query tool is off?** — built (task managed-postgres/01 · server/internal/app/analysis.go (analysisQueries); docs/SPEC.md R-3.13.10)
  The proposal's Q2.
  - [x] yes: it only describes the views and reads nothing as the query role _(recommended, built)_
  - [ ] no: it describes views that cannot be queried
  - [ ] Other:

- [ ] **A3. With CRM_QUERY_TOOL=off, migration 28 ignores every query-role problem, including ones a managed Postgres can fix** — built (server/migrations/00028_analytics.sql:65)
  Review (behaviour): The proposal (§3) and the decision of 2026-12-20 say the off switch exists because only a superuser can take the session functions (set_config, the advisory locks, pg_notify, setseed) from PUBLIC. The new condition `problem IS NOT NULL AND current_setting('crm.query_tool', true) IS DISTINCT FROM 'off'` skips every reason app_query_role_problem() gives, though. Example: an operator on Supabase follows deploy/README.md "On a managed Postgres" but leaves out `CREATE ROLE crm_query NOLOGIN` (README line 167). The DO block now says nothing, and the migration fails three statements later at `GRANT USAGE ON SCHEMA analytics TO crm_query` (line 85) with Postgres's bare `role "crm_query" does not exist`. Before, it gave the instruction 'create it (NOLOGIN) and grant it to crm_app WITH INHERIT FALSE, SET TRUE before migrating'. The same goes for a crm_query created LOGIN, BYPASSRLS, a member of another role, or not grantable WITH SET TRUE: a non-superuser administrator can fix all of these, and now none of them is reported. ReadAnalytics still checks before every query, so nothing opens up, but migration-time validation of the role is lost for more cases than the reason the switch exists. The written design says only 'the refusal is skipped when that setting is off', so it does not settle whether all reasons or just the superuser-only one should be skipped.
  - [x] Skip only the session-function reason when the tool is off. It is the more restrictive option and keeps every instruction the README's managed-Postgres SQL can act on. For example, have app_query_role_problem() report the session-function check last, as it already does, and in the DO block skip the refusal only when the tool is off and the reason starts with 'role crm_query may execute'. A cleaner way is a separate helper for the role's attributes. Then add a store test: with the tool off and no crm_query role, Migrate fails naming 'create it (NOLOGIN)'. _(recommended, built)_
  - [ ] Skip every reason when crm.query_tool is off (current behaviour)
  - [ ] Skip only the session-function reason (the one only a superuser can fix) and keep refusing a missing or misconfigured crm_query role, with its instruction
  - [ ] Refuse only a missing role (to keep its message) and skip the rest
  - [ ] Other:
  <!-- review: {"file": "server/migrations/00028_analytics.sql", "lens": "behaviour", "title": "With CRM_QUERY_TOOL=off, migration 28 ignores every query-role problem, including ones a managed Postgres can fix", "unit": "server-store"} -->

## Settled
