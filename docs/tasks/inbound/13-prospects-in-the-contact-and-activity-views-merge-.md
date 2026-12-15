---
title: 'Prospects in the contact and activity views: merge moves list members, timelines fold touch.log into its activity, activities show direction'
proposal: docs/proposals/inbound.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/contact/, server/internal/activity/, server/internal/store/, server/internal/prospect/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/lead/, server/migrations/, server/internal/ingest/, server/internal/capture/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/11]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/contact/merge_people_test.go, server/internal/activity/timeline_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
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
