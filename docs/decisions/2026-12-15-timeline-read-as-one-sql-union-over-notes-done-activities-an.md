---
title: 'Timeline read as one SQL union over notes, done activities and events'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [server]               # one or two of the spec's areas, e.g. invoicing
spec: ["3.7"]                # the docs/SPEC.md section(s)
tests: [server/internal/activity/timeline_test.go, server/internal/activity/scope_property_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/06
---

## Trigger

Task crm-core/06 builds `GET /v1/timeline` (R-3.7.9): a record's notes, done activities and the events
naming it, newest first, a page at a time, without events naming a line the reader may not see.

## Decision

- One query (`TimelinePage`) unions the record's notes, done activities and events (found by JSON
  containment on `events.entities`, served by a new GIN index `jsonb_path_ops`), ordered by
  (time, id) with a keyset cursor; it answers ids and kinds, and the rows are then read by id
  (`NotesByIDs`, `ActivitiesByIDs`, `EventsByIDs`) and the actors' names in one more query.
- Events of `activity.*` and `note.*` commands are left out, the records themselves being on the
  timeline; an event is left out when any line it names (`event_lines`) is one the reader may not see.
- Activity types live in package `activity` with the activities (not in `pipeline` with the other
  settings), so the type checks and the activities share one package.

## Alternatives turned down

- Three paged queries merged in Go: the cursor would need a position per source, and a page could need
  several round trips per source.
- A timeline table written by every command: a second copy of the events to keep in step.
- Filtering by line in Go after the query: a page could come back short or empty while more remain.
