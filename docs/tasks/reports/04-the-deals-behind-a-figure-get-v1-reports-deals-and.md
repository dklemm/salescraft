---
title: The deals behind a figure (GET /v1/reports/deals) and MCP
proposal: docs/proposals/reports.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/report/, server/internal/mcp/reports_test.go, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/command/policy.go, server/internal/store/, server/internal/deal/, server/internal/mcp/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [reports/03, agents/09] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/report/deals_test.go, server/internal/mcp/reports_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T22:08:03.949Z'
base: 6784a33ba8e31e1b299745bf987f2eb39c371013
built:
built-tree:
units: []
blocked-by:
---

## Brief

Step 4 of the `reports` proposal (docs/proposals/reports.md §6), estimated 0.5–1 day:

The deals behind a figure (`GET /v1/reports/deals`) and MCP: query ids giving the tools `pipeline_snapshot`, `forecast`, `win_loss`, `conversion_rates`, `report_deals`, their descriptions, MCP-equals-REST and line-scope tests, parity green; SPEC §3.13, §3.16

The design is in docs/proposals/reports.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/reports.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/reports.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/reports.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/report/deals_test.go`
- `server/internal/mcp/reports_test.go`

Plus the tests docs/proposals/reports.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- The four report tools already exist: the MCP adapter names each query's tool from its id
  (`pipeline.snapshot` → `pipeline_snapshot`), so no id changed. `server/internal/mcp/reports_test.go`
  covers them: MCP answer equals REST for the same agent and arguments, output schema, data fencing,
  line scope (hidden line or pipeline is the unknown one's 404).
- Not built: `report_deals` (`GET /v1/reports/deals`) needs a sqlc query in
  `server/internal/store/queries/reports.sql` (+ regenerated `store/db`) and an exported in-transaction
  loader of deal list items in `server/internal/deal/`; neither is in `owns`. Widen `owns` to them.
