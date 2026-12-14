---
title: Contact dedupe serialised by a transaction advisory lock per address and domain
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm, architecture]    # one or two of the spec's areas, e.g. invoicing
spec: ['§3.3', '§4.4']       # the docs/SPEC.md section(s)
tests: [server/internal/contact/person_test.go, server/internal/contact/organisation_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/04            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/04: creating a person whose email (or an organisation whose domain) the workspace already
has must answer the existing record (docs/SPEC.md §3.3, R-3.3.2, R-3.3.3), and the proposal's tests ask
for "dedupe under concurrent creates (two transactions, one person)". A plain lookup-then-insert lets two
transactions both miss the other's uncommitted row; the unique index then fails the second with an error
in an aborted transaction, which cannot go on to answer the existing record.

## Decision

Every command that claims an address or a domain (`person.create`, `person.update` with `emails`,
`organisation.create`, `organisation.update` with `domains`) first takes
`pg_advisory_xact_lock(hashtextextended('contact:<workspace>:email:<address>'))` (or `domain:`) for each
value, in sorted order, then looks the values up and inserts. Under READ COMMITTED each statement after
the lock sees what the holder committed, so the second of two concurrent creates finds the first's
record and answers it (`created: false`). The unique keys on `person_emails (workspace_id, email)` and
`organisation_domains (workspace_id, domain)` stay as the database's guarantee. Sorted order keeps two
writes from waiting on each other in a cycle; the keys are prefixed by kind so emails and domains never
share a lock.

## Alternatives turned down

- **`INSERT ... ON CONFLICT DO NOTHING` and re-reading:** the person row is inserted before its emails,
  so a conflict on an email leaves a person without the address, to be rolled back with a savepoint;
  more moving parts than a lock, and the order of a person's several addresses makes it messier.
- **SERIALIZABLE isolation with a retry:** the store runs every transaction READ COMMITTED; a retry
  loop in the command layer for one feature would change the layer for everyone.
- **One lock per workspace for all contact writes:** serialises every create and update of people in a
  workspace, including imports and agents writing in bulk.

## Conventions taken during the build

- Lookups answer the holder of the first value held, in the order the client gave them.
- A deleted record keeps its addresses and domains (so restoring it never collides); creating one with
  them is `409 person_deleted` / `organisation_deleted`, naming the record.
