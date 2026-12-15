---
title: PQL evaluations take turns with rule changes through a per-product advisory lock
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.10.9, R-3.10.6]                     # the docs/SPEC.md section(s)
tests: [server/internal/pql/commands_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/08             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/08 (PQL rules). A rule command evaluates the product's leads in its transaction and
ingest.record evaluates its lead in its own. Under READ COMMITTED the two miss each other: an event
in flight does not see a rule being created, and the rule's evaluation does not see the event's
signal, so the lead ends without the match both would give it, or the rule command overwrites the
lead with a result computed before the event.

## Decision

- A transaction-scoped advisory lock per product (`pql:<workspace>:<product>`, queries
  `LockPqlProduct` and `SharePqlProduct`): the rule commands hold it exclusively, ingest.record shares
  it from the product's lookup on, before the product user's lock. Events of one product still run side
  by side; a rule change waits for the events in flight and they wait for it.
- Lock order: the line (shared), the product's evaluations, then the rule's row (rule commands) or the
  product user and the lead (ingest). Lead commands take no PQL lock, so nothing waits in a cycle.
- Writing a lead's PQL fields (`SetLeadsPql`) bumps neither its version nor its `updated_at`: no
  command edits them, so a person's If-Match stays good (docs/assumptions/inbound.md#a99).
- Leads with the same new result are written in one statement.
- Pinned by `TestRuleChangesWaitForEventsInFlight` and `TestEventsWaitForRuleChangesInFlight` (the
  latter fails when ingest.record does not share the lock) and `TestRuleChangesAndEventsTakeTurns`.

## Alternatives turned down

- `SELECT ... FOR UPDATE` on the product row in rule commands and `FOR SHARE` in ingest: also
  serialises `product.update`, `product.archive` and `ingest_key.create` against every event, and adds
  a row lock order with the line's that the catalogue commands do not share.
- SERIALIZABLE transactions for both: retries on every conflict, for a whole batch of events.
- A nightly or queued re-evaluation that repairs what concurrent runs missed: no job runner in v0.1
  (docs/proposals/inbound.md §3), and the flag would be wrong until it ran.
- Bumping the lead's version on a PQL change: every event matching a rule would make a person's open
  lead drawer answer 409 on their next action.

## Tried and abandoned

- A test that races rule changes against events and checks the end state passed with and without
  the lock (the window is too small to hit reliably); it stays as a no-deadlock check, and the two
  deterministic tests above pin the lock itself.
