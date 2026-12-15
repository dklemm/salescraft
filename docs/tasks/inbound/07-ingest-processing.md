---
title: Ingest processing
proposal: docs/proposals/inbound.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/cmd/crmd/, server/internal/ingest/, server/migrations/, server/internal/store/, server/internal/app/, docs/SPEC.md, api/, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/02, inbound/06] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/ingest/record_test.go, server/internal/ingest/duplicate_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 7 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

Ingest processing: `product_users`, `signals`, `ingest.record` (match or create person and organisation, relationship status, signal, lead per product)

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

Also: `crmd serve` passes `app.WithIngest(st, secrets)` (secrets from CRM_INGEST_KEY, nil without it) to
app.Commands and MountAPI since inbound/06. Once ingest.record exists, pin it end to end in
server/cmd/crmd/main_test.go: TestServeTurnsIngestOnWithItsKey, with a workspace (createWorkspaceCmd, Host
`acme.crm.test`): unset, POST /ingest/v1/events answers 503; set, an unsigned request answers 401.

## Tests

- `server/internal/ingest/record_test.go`
- `server/internal/ingest/duplicate_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
