---
title: Outreach rules as data
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/outreach/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/command/policy.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/01]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/outreach/decide_property_test.go, server/internal/outreach/golden_test.go, server/internal/outreach/commands_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T08:18:26.504Z'
base: c73587293d7b4f4deecdafc00c170b24f0fd9ab6
built: '2026-12-16T08:45:40.566Z'
built-tree: f9f29098cc30a69a1f764858ae692152899d87dc
units: [api-contract, server-agents, server-core, server-store, web]
blocked-by:
---

## Brief

Step 4 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

Outreach rules as data: global rule tables and ccTLD map seeded, workspace settings and verified countries, `outreach_decide` in SQL, facts collection, `outreach.*` commands and queries; spec §3.14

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

- `server/internal/outreach/decide_property_test.go`
- `server/internal/outreach/golden_test.go`
- `server/internal/outreach/commands_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Migration 25 (`server/migrations/00025_outreach_rules.sql`): global read-only `outreach_rule_sets`,
  `outreach_rules`, `country_tlds` (seeded: set `default` v1 with `do-not-contact`, `DACH-cold-email`,
  `unverified-cold-email`; every delegated ccTLD, `uk` → GB, `io`/`co`/`ai`/`tv`/`me` no hint);
  tenant `outreach_settings`, `outreach_verified_countries`, `outreach_workspace_rules`; the function
  `outreach_decide`. Decision:
  docs/decisions/2026-12-16-outreach-rules-global-read-only-reference-tables-workspace-d.md.
- Package `server/internal/outreach`: `Collect` (facts), `Decide`, `Check`, `Decision.Outcome`
  (for agents/05's TxCheck), the `outreach.*` commands and the reader; queries registered in
  `server/internal/app/outreach.go`; three read entries in `command/policy.go` (A18).
- Spec: §3.14 R-3.14.1 to R-3.14.6, §4.4 "Outreach rules", §5.3 routes, tag and codes.
- Assumptions made here (reported to the workflow for docs/assumptions/agents.md): a person without a
  relationship takes their linked organisations' (each counted, stricter wins); an organisation's web
  domains are its TLD hint; workspace rules are keyed by the admin, permanent and overridable by a
  person; re-verifying a country is 409 `outreach_country_verified`; the rules, verified countries and
  eligibility are readable with permission `data` (agents too), eligibility of a line the reader may
  not work in is 403 `business_line_forbidden`.
- Note for agents/05: `outreach` imports `contact` (bases, statuses, attribution, not-found errors), so
  embedding eligibility in contact's outputs must happen outside `contact` (e.g. in `app`), or the
  types move.
