---
title: 'ingest.record finds people through product_users, takes turns per product user, and knows duplicates by the signals'' unique event id'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [§3.10]                # the docs/SPEC.md section(s)
tests: [server/internal/ingest/record_test.go, server/internal/ingest/duplicate_test.go, server/internal/store/ingest_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/07             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/07 builds `ingest.record` (docs/proposals/inbound.md §3 "Product-led ingest"): each product
event matches or creates the person, organisation, relationships and lead, and records a signal, in a
command of its own, while the same product may send the same event again (retries) or several events of
one user at once. Packages `contact` and `lead` are outside the task's paths.

## Decision

- `product_users` (product, external user id, person) is how later events find the person; a person
  merged away is followed through `merged_into` when an event arrives, and the product user is moved to
  the survivor then (the app role may update only `product_users.person_id`).
- Each run takes a transaction-scoped advisory lock on (workspace, product, external user id)
  (`LockProductUser`) before anything else that reads, so concurrent events of one user find the person,
  lead and signal the first one wrote.
- A duplicate is known by the event id kept on the signal, `UNIQUE (workspace_id, product_id,
  external_event_id)`: checked after the lock (`SignalExists`), and a unique violation on insert (the
  same id for two users at once) is mapped to `ingest_event_duplicate`. The error rolls the transaction
  back, so a duplicate writes nothing, not even an event.
- Like capture.submit (decision 2026-12-15-capture-submit-writes-its-lead-with-its-own-query-and-crm-co.md),
  it writes its lead with its own query (`CreateIngestLead`) and goes through crm-core's in-transaction
  entry points for people, organisations and relationships; the relationship rule is a pure function,
  `ingest.RelationshipAfter`, which reuses `capture.MergeBasis` for the basis.
- `ingest.record` is a separate exported command (`ingest.Record`), registered by `app.Commands` next to
  the key commands, so the endpoint's own tests keep registering a stand-in under the same name.

## Alternatives turned down

- Idempotency keys for duplicates: they last 24 hours and are per actor (a rotated key would not see
  the old key's events); the event id on the signal lasts as long as the signal.
- Locking the product row per event: serialises all of a product's events, not one user's.
- Moving `product_users` and signals in the merge commands: right in the long run, but package
  `contact` is outside this task; following `merged_into` lazily keeps events working until the merge
  moves them (a follow-up for the task that changes merges).
