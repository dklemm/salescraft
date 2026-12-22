---
title: The query tool can be switched off for a managed Postgres
proposal: docs/proposals/managed-postgres.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/config/, server/internal/store/, server/migrations/, server/internal/app/, server/internal/mcp/, server/cmd/crmd/, server/internal/testutil/, deploy/, scripts/, web/src/test/] # the paths this task changes; nobody else edits them meanwhile
depends-on: []               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §4.4, docs/SPEC.md R-3.13.10, docs/SPEC.md §4.6] # the docs/SPEC.md section(s)
acceptance: [server/internal/store/role_test.go, server/internal/config/config_test.go, server/internal/mcp/mcp_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-20T21:44:45.971Z'
base: d61fc37410a67a2dfe1e7534784b30d2cd89db78
built: '2026-12-20T22:17:38.322Z'
units: [infra, public-docs, server-agents, server-core, server-store]
blocked-by:
---

## Brief
Build docs/proposals/managed-postgres.md §3 as one change:

- `CRM_QUERY_TOOL` (`on`, the default, or `off`) in `server/internal/config`, logged, read by `crmd
  serve` and `crmd admin migrate`.
- `store.Migrate` takes the choice; for off it sets the session setting `crm.query_tool` to `off` on
  its connections after connecting. Migration 28's refusal is skipped when that setting is `off`.
- With off, `app.Queries` leaves the query `query` out: no REST route, no MCP tool.
- `deploy/README.md` "On a managed Postgres"; `deploy/compose.yml` and `deploy/.env.example` carry the
  variable; README.md says the SQL tool needs a Postgres with a superuser.
- docs/SPEC.md §4.4, §4.6 and R-3.13.10, and a decision that names
  docs/decisions/2026-12-16-the-query-tool-s-session-functions-are-revoked-by-the-deploy.md.

Done: the tests of the proposal's §5 pass, and the gate.

## Built
- docs/SPEC.md, docs/decisions/ and README.md are changed by this task but are not in `owns`: `main`'s
  work file owns `docs`, and `discipline tasks start` refuses a task whose paths overlap it. This
  branch lives in a fork (dklemm/salescraft) where nobody works on `main`; whoever merges it reconciles
  the spec text.
- `scripts/` and `web/src/test/` are in `owns` for fixes the gate needed, not for the feature:
  scripts/deploy_test.sh and scripts/e2e.sh assumed GNU sed and tar (macOS), and
  web/src/test/setup.ts now runs animation frames inside act (Radix's toast announcer made a test
  fail under load; regression test web/src/test/setup.test.tsx).
- Review loop 2026-12-22 (run wf_58dd48f4-88d): 6 fixed, 2 rejected, 1 assumed
  (docs/assumptions/managed-postgres.md#a3).
