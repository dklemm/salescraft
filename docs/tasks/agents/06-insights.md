---
title: Insights
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/insight/, server/internal/app/, server/migrations/, server/internal/store/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/command/policy.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/03]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/insight/insight_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T09:32:25.499Z'
base: 374631a329c000977e4176c686e4fb9c1db00a0a
built: '2026-12-16T10:05:18.880Z'
built-tree: 957afda5c3116674d92a0ac03e8db5495cb3ca68
units: [api-contract, server-agents, server-core, server-store, web]
blocked-by:
---

## Brief

Step 6 of the `agents` proposal (docs/proposals/agents.md §6), estimated 0.5 day:

Insights: table, `insight.create/accept/dismiss`, accept into proposals, queries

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

- `server/internal/insight/insight_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Migration 26 (`insights`, `proposals.insight_id`), queries in `store/queries/insights.sql`, package
  `server/internal/insight` (commands, reader, schema check), `app/insights.go` (queries), policy table
  entries and the propose path's exported pieces (`Delegates`, `DecodeInput`, `AuthoriseAgent`,
  `Preview`) in `command/policy.go`, composed by `insight` (its suggestion checks and proposals, so its
  tests keep `command` above the coverage gate); spec R-3.13.8 and
  §4.4. Decision: docs/decisions/2026-12-16-accepting-an-insight-proposes-its-suggestions-through-comman.md.
- Conventions: accept and dismiss take an optional `If-Match` (the insight's version); the feed is
  newest first; an insight's lines are its scope's and its suggestions' inputs'; a dismissal carries
  no reason.
- Assumptions (docs/assumptions/agents.md): #a37 only agents post insights; #a38 accepting is all or
  nothing; #a39 a suggestion the agent's policy denies is refused; #a40 who reads insights; #a41 the
  outreach rules check accepted suggestions at approval, not at acceptance.
