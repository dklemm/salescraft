---
title: The query tool
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/analysis/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/command/policy.go, server/internal/testutil/, deploy/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/04, agents/06, agents/07] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/analysis/query_test.go, server/internal/analysis/query_security_test.go, server/internal/store/role_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T13:38:35.722Z'
base: 4719106af9eb985963ccb66065915ffa1f30f5f1
built: '2026-12-16T14:15:07.621Z'
built-tree: 340db1a6f1ffc0bb553d43ba1ff0d74b5a43b79c
units: [api-contract, infra, server-agents, server-core, server-store, web]
blocked-by:
---

## Brief

Step 8 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

The `query` tool: `crm_query` role, `analytics` views, revoked session functions, read-only runner with timeout, row and size limits, schema description; spec §4.4

The design is in docs/proposals/agents.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/agents.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/agents.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/agents.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/analysis/query_test.go`
- `server/internal/analysis/query_security_test.go`
- `server/internal/store/role_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Migration 28 (`server/migrations/00028_analytics.sql`): `app_query_role_problem()` (refuses an unsafe
  or unprepared `crm_query`), `app_line_visible`, the schema `analytics` with the 19 views of the design
  (security barriers, commented), `app_outreach_rules` (SECURITY DEFINER) for `outreach_eligibility`.
- `store.ReadAnalytics` (`server/internal/store/analytics.go`): the read-only transaction as `crm_query`,
  the raw connection for the caller's SQL, the reset afterwards; `SessionFunctionsSQL` and
  `QueryRoleStatements`, run by `deploy/compose.yml`'s db-init and by testutil (template, `NewEmptyDB`).
- `analysis.Reader.Query` and `.Schema` (`query.go`, `schema.go`); `GET /v1/analysis/query` (`query`) and
  `GET /v1/analysis/schema` (`analysis_schema`) in `server/internal/app/analysis.go`, category `read`;
  telemetry wired in `MountCRM`. Spec R-3.13.10, §4.4 "The query role", §4.6 db-init, §5.3 codes.
- Decisions: docs/decisions/2026-12-16-the-query-tool-s-session-functions-are-revoked-by-the-deploy.md,
  docs/decisions/2026-12-16-the-query-tool-runs-on-the-raw-extended-protocol-inside-a-ro.md,
  docs/decisions/2026-12-16-the-outreach-eligibility-view-decides-through-a-security-def.md.
- Assumptions (spec markers agents.md#a58 to #a63): GET with the SQL in the query string, as httpapi has
  no queries with a body (a58); the session functions revoked by the deployment's superuser, migration 28
  and every query checking it (a59); the input limits and parameters as text (a60); the answer's shape
  (a61); what the views show (a62); the shape of `outreach_eligibility` (a63).
- Tests: `server/internal/analysis/query_test.go`, `query_security_test.go`, `eligibility_test.go` (rapid:
  the view agrees with `outreach.Check`), `server/internal/store/role_test.go` (the role's privileges, the
  problem check, the unprepared database, the transaction's scope and reset, the line scope failing
  closed, db-init pinned to the constants), `server/internal/app/analysis_test.go` (`TestQueryOverREST`),
  `server/internal/testutil/postgres_test.go`.
