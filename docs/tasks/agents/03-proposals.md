---
title: Proposals
proposal: docs/proposals/agents.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/proposal/, server/internal/command/, server/internal/httpapi/, server/internal/app/, server/migrations/, server/internal/store/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/deal/deal_test.go, server/internal/workspace/access_test.go, server/cmd/crmd/main.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/02]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/proposal/proposal_test.go, server/internal/proposal/approve_test.go, server/internal/command/propose_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 3 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

Proposals: table, the propose path in the layer, `proposal.approve` (one event, re-checked) and `proposal.reject`, expiry on read, list/get with preview, `202` over REST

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

- Make the agent policy check part of the default check chain (left from agents/01: `command.PolicyChecks()`
  is built and tested but not in `DefaultChecks`). Turning it on breaks tests whose agents run commands
  without a policy: server/internal/deal/deal_test.go (TestAgentsOwnNothingAndConcurrentCreatesRankApart,
  TestStageChangesAtTheRunsTime) and server/internal/workspace/access_test.go (TestLineAccessProperty).
  Give those tests' agents explicit policy overrides; the expectations stay as they are. Then remove
  agents/02's stopgap, app.autonomyRunner (the REST adapter applying the policy itself; decision
  2026-12-16-agents-autonomy-policy-applied-by-the-rest-adapter-until-the.md), or pass
  WithChecks(PolicyChecks()...) in server/cmd/crmd/main.go, so every adapter (MCP too) gets it.

## Tests

- `server/internal/proposal/proposal_test.go`
- `server/internal/proposal/approve_test.go`
- `server/internal/command/propose_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
