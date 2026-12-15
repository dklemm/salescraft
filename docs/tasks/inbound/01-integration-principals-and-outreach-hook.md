---
title: Integration principals and outreach hook
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/command/, server/migrations/, server/internal/store/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/10]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/command/integration_test.go, server/internal/command/outreach_test.go, server/internal/store/events_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T12:31:04.349Z'
base: 28880cb2cb6f60f34b3ae5e6e8c92a7291557888
built: '2026-12-15T12:42:11.452Z'
built-tree: d8bf13860be291b8778591696c2da75c0aa10fb2
units: [server-core, server-store]
blocked-by:
---

## Brief

Step 1 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 0.5 day:

Integration principals and outreach hook: actor kind `integration` with a scope, `PermIngest`, `IntegrationScope` check, `OutreachScoped` and `OutreachOverride`, migration widening the actor-kind CHECKs

The design is in docs/proposals/inbound.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/inbound.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/inbound.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/inbound.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/command/integration_test.go`
- `server/internal/command/outreach_test.go`
- `server/internal/store/events_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Builds on docs/assumptions/inbound.md#a1 (integration principals, not agents); marked in SPEC §2, §3.12.
- `command.ActorIntegration` with `Actor.Scope`; `PermIngest`; `IntegrationScope` in `DefaultChecks`
  between `RolePermission` and `BusinessLineAccess`; an integration with a role, other than one line, no
  scope or an approver is a bug (not a client error), as is a scope on any other kind.
- Migration 00012: `app_actor_kind_ok` gains `integration`; the `events` and `idempotency_keys`
  actor-kind CHECKs now call it (one list in the database).
- Outreach hook (decision 2026-12-15-outreach-hook-outreachtargets-on-the-input-enforced-when-the.md):
  `OutreachScoped.OutreachTargets()` (the agents proposal's name), `command.OutreachCommands` enforced by
  `NewRegistry`, `OutreachOverride` as an optional input field validated by the layer (1–1,000
  characters, not blank) and recorded in the event's arguments.
