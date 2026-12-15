---
title: 'The API''s actor kind enums list integration; the added response enum value is accepted once'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [api, inbound]         # one or two of the spec's areas, e.g. invoicing
spec: ['§2', '§3.12']        # the docs/SPEC.md section(s)
tests: [server/internal/contact/actor_kinds_test.go, server/internal/activity/actor_kinds_test.go, web/src/features/timeline/Timeline.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/01             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The review loop (findings server-store#1 and server-core#2) found that task inbound/01 added the actor
kind `integration` (docs/SPEC.md §2, §3.12; assumed, docs/assumptions/inbound.md#a1) to the database
and to `command.ActorKinds`, while the API contract's two actor enums (`Attribution.kind`, used for
createdBy, author and doneBy, and the timeline's `Actor.kind`) still listed only user, agent and system.
Once a capture token or an ingest key creates a record (inbound/02 onwards), responses would carry a
value the contract excludes.

## Decision

- Both enums list exactly `command.ActorKinds`; a test per enum holds them together, so a future kind
  cannot drift the same way.
- The web names an integration as one: "An integration" in sentences, an "Integration" badge in the
  timeline (12 locales), never as a former member or as the CRM.
- `oasdiff` reports the added value as a breaking response change
  (`response-property-enum-value-added`). It is accepted once in `api/oasdiff-ignore.txt`: no response
  carries the value yet (nothing writes an integration row before inbound/02), and the only client of
  the contract today is our own web, regenerated in the same change. Remove those lines once this
  change is the base of every check.

## Alternatives turned down

- Leave the enums until a task that writes integration rows: the contract would be wrong the moment
  that task lands, and nothing in the inbound tasks planned the change.
- Declare the enums `x-extensible-enum`: it would change how every client generator types the field
  (an open string instead of a union), losing the exhaustive switch the web relies on; reconsider when
  external clients exist and the kinds are expected to grow often.
