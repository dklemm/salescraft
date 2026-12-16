---
title: 'Prospects in the contact and activity views: merge moves list members, timelines fold touch.log into its activity, activities show direction'
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/contact/, server/internal/activity/, server/internal/store/, server/internal/prospect/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/lead/, server/migrations/, server/internal/ingest/, server/internal/capture/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/11]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/contact/merge_people_test.go, server/internal/activity/timeline_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T03:21:02.492Z'
base: 5b997e2f566fca4895e21db3dd8a78a49d93c8ed
built: '2026-12-16T03:43:43.407Z'
built-tree: eecfa732f60f967b547a1f55e07e9db8eb29aba6
units: [api-contract, server-crm, server-inbound, server-store, web]
blocked-by:
---

## Brief

Follow-ups inbound/11's builder found outside its paths (docs/proposals/inbound.md, §3.11 prospect lists
and touches):
- Merging people or organisations (package contact, R-3.3 merge) moves prospect_list_members to the
  survivor, de-duplicated (a person on a list twice ends up once), recorded in the merge event.
- The timeline query (package activity) folds `touch.log` events into the activity they created, the way
  it already does for activity.* and note.* events, so a touch is not shown twice.
- The activity queries show `activities.direction` (inbound/outbound) where touch.log set it.
- Merging people or organisations also moves their leads to the survivor (left from inbound/02).
- Notes and activities can be linked to a lead (note.create/activity.create accept a lead, the lead's
  timeline shows them), as the proposal's §3 lead drawer needs (left from inbound/02).
- Merging people also moves their product users and product leads (left from inbound/07): today
  ingest follows `merged_into` on the next event, but the merged person's product lead stays with them
  and the survivor gets a second one. Signals' `person_id` already moves with `person.merge`
  (`MovePersonSignals`, A95); do not move them again. `UPDATE (person_id)` on `product_users` is already
  granted (migration 00018), so moving product users needs no migration. Re-pointing the merged lead's
  signals at the survivor's lead needs an `UPDATE (lead_id)` grant on `signals` (a migration).
- Machine sources (ingest, `capture.submit`) cannot fill a workspace's required person custom fields,
  so today every such event is refused as `invalid_input` (left from inbound/07). Build the
  recommended option and list it as an assumption: a person created by ingest or capture is created
  without the required custom fields (they are required of people and agents editing the record),
  and the UI shows them as missing.
Tests against the real database for each, including a cross-workspace case for the merge.

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Merges (R-3.3.8; `server/internal/contact/merge.go`, `merge_people.go`, `store/queries/merge.sql`):
  both kinds move leads (deleted ones too) and places on prospect lists; a list both are on keeps the
  survivor's place, excluded with the merged one's reason when only the merged one's was (assumption
  a144). Person merges also move product users and fold a product lead both have into the survivor's
  (signals re-pointed, the merged lead deleted; `moved.combinedLeads`); the survivor's lead is not
  re-evaluated by PQL until the next event (`pql` imports `contact`, so `contact` cannot call it;
  assumption a145). Leads' and lists' lines count for the merge's line check (403
  business_line_forbidden). The answer and event carry `moved.leads`, `listMembers`,
  `combinedListMembers`, `combinedLeads`.
- Migration 22 (`server/migrations/00022_lead_links.sql`): `activities.lead_id`, `notes.lead_id` with the
  lead's line through a composite FK (docs/decisions/2026-12-16-activities-and-notes-of-a-lead-hold-the-lead-s-line-through-.md);
  `GRANT UPDATE (lead_id) ON signals`.
- Activities and notes take `leadId` (R-3.7.2, R-3.7.5; `lead.LockForLink`); the lead's timeline shows
  them, planned and pinned too (R-3.7.9). The timeline folds `touch.log` events into their activity;
  activities answer `direction` and `leadId` (R-3.7.10). `GET /v1/activities` has no `lead` filter yet
  (its adapter is in `server/internal/app/`, outside this task).
- Ingest and capture create people and organisations without the workspace's required custom fields
  (`contact.FromMachine()`; assumption a146;
  docs/decisions/2026-12-16-machine-sources-create-contacts-through-an-entry-option-that.md). The web
  UI showing them as missing is not built: `web/src/features/contacts/` is outside this task's paths.
- Supersedes the "not yet" answers built for docs/assumptions/inbound.md#a43 and #a44 (the brief asks
  for both); their spec markers are gone from R-3.5.6.
