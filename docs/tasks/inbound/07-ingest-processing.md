---
title: Ingest processing
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/cmd/crmd/, server/internal/ingest/, server/migrations/, server/internal/store/, server/internal/app/, docs/SPEC.md, api/, web/src/api/generated/, server/internal/capture/, server/internal/contact/merge_people.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/02, inbound/06] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/ingest/record_test.go, server/internal/ingest/duplicate_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T20:41:34.885Z'
base: 77bf77f3257d89f033ccb29c5b436f76cdc05a37
built: '2026-12-15T21:01:31.108Z'
built-tree: c81eeb19b379876c25ad850d32533c599ddbaa56
units: [api-contract, server-core, server-inbound, server-store, web]
blocked-by:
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

- Builds on docs/assumptions/inbound.md#a5, #a7, #a8, #a9, #a25; SPEC R-3.10.6 (ingest.record),
  R-3.10.7 (tables, signals query), §4.4 data, §4.6 `CRM_INGEST_KEY` row, §5 query list.
- Migration 00018: `product_users` (app role may change only `person_id`) and `signals` (append-only);
  isolation fixtures for both; constraint test (server/internal/store/ingest_test.go).
- `server/internal/ingest/record.go`: `ingest.Record` (registered in `app.Commands`), pure
  `RelationshipAfter`, `LeadTitle`, `PersonName` (property-tested). `signals.go`: `Reader.Signals` behind
  `GET /v1/leads/{id}/signals`. Decision
  docs/decisions/2026-12-15-ingest-record-finds-people-through-product-users-takes-turns.md.
- The endpoint's 503 now names CRM_INGEST_KEY only (ingest.record exists); contract test changed with it.
- `crmd serve` pinned end to end: `TestServeTurnsIngestOnWithItsKey` (server/cmd/crmd/main_test.go).
- Assumptions made where the spec was silent (marked #a88 to #a94 in the spec): an event changes no
  person's name or addresses (#a88); a name-only organisation is matched among the person's own by name
  (#a89); subscribed/cancelled move the status from any status but do_not_contact, for the person's and
  the organisation's relationship (#a90); a deleted lead is not in use, a new one opens (#a91); the new
  lead's title `<person> · <product>` (#a92); required lead custom fields do not hold up an event (#a93);
  signals read through `GET /v1/leads/{id}/signals`, 50 newest (#a94).
- Left for others (outside this task's paths): merges (package contact, inbound/13) do not move
  `product_users`, `signals` or product leads yet; ingest follows `merged_into` when the next event
  arrives, but the merged person's product lead stays with them and the survivor gets a new lead.
  Required person custom fields refuse an event (`person.create`'s rule).
