---
title: 'Activities and notes of a lead hold the lead''s line through a composite foreign key, as deals do'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.7.2, R-3.7.5, R-3.7.7, R-3.7.9, '§4.4 Lead links']
tests: [server/internal/activity/timeline_test.go, server/internal/store/activities_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/13             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/13: "Notes and activities can be linked to a lead (note.create/activity.create accept a
lead, the lead's timeline shows them), as the proposal's §3 lead drawer needs" (left from inbound/02,
docs/assumptions/inbound.md#a43).

## Decision

Migration 22 adds `lead_id` to `activities` and `notes`. A record linked to a lead takes the lead's
business line in `business_line_id`, enforced by a composite foreign key `(workspace_id,
business_line_id, lead_id)` to a new unique key `leads (workspace_id, business_line_id, id)`, exactly
as the deal link is; the CHECK becomes "a line exactly when linked to a deal or a lead". A deal and a
lead named together must share a line (the command answers `422 invalid_input` first; the two foreign
keys hold it in the database). All line scoping (R-2.6) then follows unchanged from `business_line_id`:
lists, timelines, Today, `lockActivity`. `activity` reaches the lead through `lead.LockForLink` (lock the
lead, share its line), the way it reaches deals through `deal.LockForActivity`.

## Alternatives turned down

- A lead link without a line (as person and organisation links are): a lead is seen only by those who
  may see its line (R-3.5), so its notes would leak to every member.
- A join table `lead_activities`/`lead_notes`: two more tenant tables, and every scoped query would
  join them; the column is how the deal link already works.
- Moving a lead's activities and notes to the deal on `lead.convert`: not asked for; the deal's
  timeline would lose where they came from. Left for a decision if the drawer needs it.

## Conventions taken during the build

- `GET /v1/activities` gets no `lead` filter yet: its adapter is in `server/internal/app/`, outside the
  task's paths. The reader's `Filter.Lead` is there for the timeline's planned activities.
