---
title: 'Lead status rules live in a pure transition table, with database CHECKs tying each status to its fields'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [leads]                # one or two of the spec's areas, e.g. invoicing
spec: ['3.5']                # the docs/SPEC.md section(s)
tests: [server/internal/lead/transition_test.go, server/internal/lead/commands_test.go, server/internal/store/leads_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/02             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/02 (leads) needs a lead's status (`new`, `qualified`, `disqualified`, `converted`) to move
only along the triage the proposal describes, and the row's fields (the converted deal, the
disqualification reason and note) to stay true to the status, whichever command or later step (ingest,
import, PQL evaluation) writes the row.

## Decision

- The moves are one pure function, `lead.Transition(from, action)` over a table
  (`server/internal/lead/transition.go`); every status command calls it after locking the lead and
  answers `409 lead_status_conflict` for a move it refuses (docs/SPEC.md R-3.5.3). It is tested over the
  full table and by a property test over random action sequences, and against the database by a
  property test that runs random command sequences.
- Migration 16 CHECKs what a status implies: `converted` exactly with `converted_deal_id`,
  `disqualified` exactly with a reason, a note only when disqualified, a score only with who set it, a
  PQL score exactly with matched rules. A partial unique index keeps one lead in use per person and
  product (docs/assumptions/inbound.md#a7).

## Alternatives turned down

- A Postgres trigger enforcing the moves: the transitions would be invisible to the Go code and its
  tests, and the error could not carry the command's problem code.
- Only Go checks without CHECKs: a later step writing leads (ingest, import) could leave a row whose
  fields disagree with its status.
- A status-history table: nothing in the spec reads one yet; the events record every move.
