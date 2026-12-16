---
title: Proposals
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/proposal/, server/internal/command/, server/internal/httpapi/, server/internal/app/, server/migrations/, server/internal/store/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/deal/deal_test.go, server/internal/workspace/access_test.go, server/cmd/crmd/main.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/02]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/proposal/proposal_test.go, server/internal/proposal/approve_test.go, server/internal/command/propose_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T07:00:58.641Z'
base: d0603b8459815aff87a40ecbebb89799f4962819
built: '2026-12-16T07:34:39.081Z'
built-tree: 19df49861608f2d234465e08f57c49457f82d5da
units: [api-contract, server-agents, server-core, server-store, web]
blocked-by:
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

- Table `proposals` and `idempotency_keys.proposed` (migration 24), isolation fixture; the propose path
  in the layer (`command/propose.go`: checks, validation, in-transaction checks, a dry run of the handler
  in a rolled-back savepoint for the preview and the lines, the Proposal, one `proposal.create` event,
  idempotent); delegation (`command/delegate.go`, `command.DefineDelegating`) for `proposal.approve` (one
  event, the command's, `approved_by` set, re-checked as the agent now); package `server/internal/proposal`
  (`proposal.approve`, `proposal.reject`, `proposals.list`, `proposals.get`, expiry on read); REST `202
  {proposal}` and the `CRM-Rationale` header; spec R-3.12.4, R-3.12.5, R-3.13.7, §4.4, §5.3.
- The policy is in the chain of the layer crmd serves through (`app.NewLayer` with
  `command.PolicyChecks()`, used by `cmd/crmd/main.go`), not in `DefaultChecks`: three more tests outside
  this task's paths break otherwise (activity, contact, csvimport); `app.autonomyRunner` removed
  (docs/decisions/2026-12-16-agents-autonomy-policy-in-the-chain-of-the-layer-crmd-serves.md). The
  deal and workspace tests named in the brief were left unchanged: nothing breaks them now.
- Decisions: the preview as a rolled-back run
  (docs/decisions/2026-12-16-a-proposal-s-preview-is-its-command-run-in-a-savepoint-and-r.md), approval by
  delegation (docs/decisions/2026-12-16-approving-a-proposal-runs-its-command-by-delegation-in-the-c.md).
- Assumptions (proposed numbers, as the spec marks them): a24 the policy chain on crmd's layer rather than
  `DefaultChecks`; a25 the preview is the command's dry run at proposal time (no `command.Previewer`);
  a26 a rejection's reason optional, not blank, up to 1,000 characters; a27 a proposal of a line the
  person may not work in is `404 proposal_not_found` (not 403).
