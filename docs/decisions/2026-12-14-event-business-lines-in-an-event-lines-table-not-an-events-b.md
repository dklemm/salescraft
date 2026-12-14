---
title: 'Event business lines in an event_lines table, not an events.business_lines array'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm, architecture]    # one or two of the spec's areas, e.g. invoicing
spec: ['§3.12', '§4.4']       # the docs/SPEC.md section(s)
tests: [server/internal/command/event_lines_test.go, server/internal/store/isolation_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/02            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/02 builds the proposal's `EntityRef.BusinessLine` → events' business lines, so a
timeline can leave out an event naming a line its reader may not see (docs/proposals/crm-core.md
§3.1, R-2.6). The proposal sketched it as a column, `events.business_lines uuid[]` with a GIN index.

## Decision

The lines of an event are rows of their own: `event_lines (workspace_id, event_id,
business_line_id)`, primary key on all three, composite foreign keys to `events` and
`business_lines`, an index on `(workspace_id, business_line_id)`, the standard row-level security,
append-only for the app role (SELECT, INSERT) like the events. The command layer writes them in the
command's transaction from the entity references that carry a `BusinessLine` (each line once); an
entity of no line adds none. A timeline filters with `NOT EXISTS (SELECT FROM event_lines WHERE
event_id = e.id AND NOT <reader may see business_line_id>)`.

## Alternatives turned down

- **`events.business_lines uuid[]` with a GIN index** (the proposal's sketch): an array cannot have
  foreign keys, so a line of another workspace (or none) could be recorded; and adding a column to
  `events` changes the generated `db.Event` row that tests outside this task read by position
  (`pgx.RowToStructByPos`, e.g. `server/internal/auth/helpers_test.go`), which the task may not edit.
- **Computing an event's lines when reading** (from the entities' current lines): a record can move
  (a deal to another line's pipeline later, a deletion), so the line at the time of the event would be
  lost, and every timeline read would join every entity type.

## Tried and abandoned

The `events.business_lines` column was written first; the generated row type broke the positional
scans described above, which settled it.
