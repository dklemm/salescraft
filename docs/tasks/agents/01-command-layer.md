---
title: 'Command layer: agent policy and in-transaction checks'
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/command/, server/migrations/, server/internal/store/, docs/SPEC.md, api/, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/12, inbound/10] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/command/policy_test.go, server/internal/command/txcheck_test.go, server/internal/command/registry_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T01:34:07.687Z'
base: 8148bec8533e1f5d7a5575e93fd1932b601c6045
built: '2026-12-16T01:55:50.386Z'
built-tree: db6cc3d0985e2522594bf8b419178ab6a2b18331
units: [server-core, server-store]
blocked-by:
---

## Brief

Step 1 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

Command layer: policy defaults table, `AgentPolicy` check, in-transaction checks (`TxCheck`), `Options.Rationale`/`OutreachOverride`, `events.outreach_override`, `agent_auth` permission; spec §3.12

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

- `server/internal/command/policy_test.go`
- `server/internal/command/txcheck_test.go`
- `server/internal/command/registry_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Policy table, `AutonomyPolicy` check, `QueryPolicy`, `Actor.Policy`: `server/internal/command/policy.go`
  (spec R-3.13.1, R-3.13.2; docs/decisions/2026-12-16-autonomy-policy-one-category-table-in-policy-go-the-autonomy.md).
  The placement of commands §3.13 does not name is assumption a13.
- **`AutonomyPolicy` is not yet in `DefaultChecks`** (`command.PolicyChecks()` is the chain with it):
  wiring it fails tests in `server/internal/deal/` and `server/internal/workspace/`, outside this task's
  paths, whose agents run `deal.create`/`deal.move` and a test-only command without a policy. agents/03
  must make it the default and own those tests. No adapter builds an agent before agents/02.
- Until agents/03, `propose` is `403 approval_required` (assumption a15).
- In-transaction checks: `server/internal/command/txcheck.go` (`TxCheck`, `WithTxChecks`,
  `Tx.RecordOutreachOverride`; R-3.12.1).
- The outreach override stays the input's field; `Options` gains only `Rationale` (assumption a14,
  a16 for its limit and code). The override's record lives beside the event in
  `event_outreach_overrides` (migration 00021), not as an `events` column (R-3.12.2;
  docs/decisions/2026-12-16-outreach-overrides-recorded-beside-the-event-in-event-outrea.md).
- `agent_auth` permission (`command.PermAgentAuth`), held by agents only (spec §2).
- api/openapi.yaml and the web client are unchanged: no command or input changed.
