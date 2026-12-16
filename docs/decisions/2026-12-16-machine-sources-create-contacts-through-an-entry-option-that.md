---
title: Machine sources create contacts through an entry option that checks only the custom values given
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.9.3, R-3.10.6]
tests: [server/internal/ingest/required_test.go, server/internal/capture/required_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/13             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/13: "Machine sources (ingest, `capture.submit`) cannot fill a workspace's required person
custom fields, so today every such event is refused as `invalid_input` ... a person created by ingest
or capture is created without the required custom fields" (the product question is
docs/assumptions/inbound.md#a146).

## Decision

`contact.MatchOrCreatePerson` and `contact.MatchOrCreateOrganisation` take variadic `EntryOption`s;
`contact.FromMachine()` makes them check the custom values with `customfield.ModeUpdate` instead of
`ModeCreate`: the values given are still validated (unknown keys, types, archived fields, a required
field set to null), but a required field not given is not demanded. `ingest.record` and
`capture.submit` pass it for both the person and the organisation; `person.create`,
`organisation.create`, `lead.create` and the CSV import do not, so required fields stay required of
people and agents.

## Alternatives turned down

- Decide by actor kind (`integration`) inside `createPerson`: `capture.submit` is also run by people and
  agents (R-3.9.3), whose form cannot fill the fields either; and a rule keyed on the actor would reach
  every future integration command silently.
- A new `customfield.Mode` ("machine create"): `customfield` is outside the task's paths, and
  `ModeUpdate` already means exactly "check what is given".
- Leave organisations as they were: the same event creates an organisation as `organisation.create`
  does, and a required organisation field refuses it the same way.
