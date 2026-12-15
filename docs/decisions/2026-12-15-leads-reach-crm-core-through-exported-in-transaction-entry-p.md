---
title: Leads reach crm-core through exported in-transaction entry points; inbound/02 owns the crm-core packages it needs
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [leads, architecture]   # one or two of the spec's areas, e.g. invoicing
spec: ['3.5', '3.7']          # the docs/SPEC.md section(s)
tests: [server/internal/deal/entry_test.go, server/internal/contact/entry_test.go, server/internal/lead/commands_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound#a21            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

inbound/02's builder found that leads need crm-core's deal creation, match-or-create for people and
organisations, relationship upsert, and timeline and search registration as Go functions inside the
command's transaction; none was exported, and the task did not own those packages. It filed
docs/assumptions/inbound.md#a21 as blocking, which stopped all of inbound and agents.

## Decision

Option (a): inbound/02 owns server/internal/deal/, contact/, activity/ and search/ and adds thin
exported in-transaction wrappers (deal.Create, contact.MatchOrCreatePerson/Organisation,
contact.EnsureRelationship) and a lead entity type and hit kind in the timeline and search, with tests.
It is a choice of which paths a task may edit, technical and reversible, invisible to users, so the agent
settles it; A21 stays listed (not blocking) for people to see.

## Alternatives turned down

- (b) A separate task first for the entry points: the same change with one more hand-off.
- (c) Leads without conversion, timeline and search: drifts from the accepted proposal's §3 and §6.
- Copying crm-core's logic into internal/lead/: two sources of truth for deal and person creation (E1),
  and the duplication gate.

## In the spec

docs/proposals/inbound.md §3 (leads); docs/SPEC.md sections inbound/02 writes.
