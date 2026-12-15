---
title: 'Logged touches are activities written by package prospect, outbound by a direction column'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [outbound]             # one or two of the spec's areas, e.g. invoicing
spec: ["3.11", "3.7", "4.4"] # the docs/SPEC.md section(s)
tests: [server/internal/prospect/touch_test.go, server/internal/store/prospect_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/11             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building inbound/11 (docs/proposals/inbound.md §3, "ProspectLists and logged touches"): `touch.log`
"creates a done crm-core activity of the matching type (`email`, `call`, or the custom types
`linkedin`/`sms` that this step registers) with direction outbound". crm-core's activity creation
(`activity.insertActivity`) is unexported and `server/internal/activity/` is outside the task's paths;
activities had no direction.

## Decision

- Migration 14 adds `activities.direction` (`outbound`, `inbound` or NULL). `touch.log` writes its
  activity through its own query (`CreateTouchActivity`, `server/internal/store/queries/prospect.sql`)
  in the command's transaction: type from the channel (`email`, `call`, `linkedin`, `sms`), due and
  done at `occurredAt`, direction `outbound`, linked to the person or organisation, assigned to the
  person logging it. It reuses crm-core's exported checks (`deal.LivePerson`, `deal.LiveOrganisation`,
  `contact.ShareLine`, `contact.OwnerOf`, `contact.Creator`), so the rules stay crm-core's.
- `linkedin` and `sms` are workspace activity types registered lazily by the first touch on the
  channel (`InsertActivityTypeIfNew`, `ON CONFLICT DO NOTHING`), labelled `LinkedIn` / `SMS`, or
  `<label> (<key>)` when another type in use has the label. A type with the key the workspace already
  has is used as it is, archived or not. The event names the type registered.
- The activity has no business line (activities carry one only with a deal, by a CHECK); the event
  names it in the touch's line, so line access applies to the audit trail.

## Alternatives turned down

- Calling `activity.insertActivity` (or an exported wrapper): needs `server/internal/activity/`, outside
  the task; the activity rules reused here are already exported.
- A `touches` table beside activities: a second record of the same fact; the proposal names an
  activity with a direction.
- Making `linkedin` and `sms` built-in types: changes crm-core's built-in list, the activity types
  query and the web's names for built-in types, all outside the task.
- Seeding the two types for every workspace by migration plus a trigger on new workspaces: writes rows
  workspaces may never use, and a trigger on `workspaces` runs outside the tenant transaction's
  conventions.

## Conventions taken during the build

- The activity's subject is the summary's first line that is not blank, cut to 200 characters; its
  description the summary.
- `direction` is not yet shown by the activity queries (package activity); `touch.log` answers it.
