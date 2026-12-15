---
title: capture.submit writes its lead with its own query and crm-core's entry points, not through lead.create
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [§3.9]                 # the docs/SPEC.md section(s)
tests: [server/internal/capture/capture_test.go, server/internal/capture/basis_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/04             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

`capture.submit` (task inbound/04) opens a lead with a source, attribution and consent in the same
transaction as the person, organisation and relationships. `lead.create` has no in-transaction entry
point, writes attribution `{}` and no consent, and package `lead` is outside the task's paths.

## Decision

- Package capture inserts the lead with its own query (`CreateCapturedLead`, with `consent`) and
  applies the rules lead.create applies through the exported entry points: `contact.ShareLine`,
  `contact.MatchOrCreatePerson`/`MatchOrCreateOrganisation`, `contact.OwnerOf`,
  `contact.CustomValues`/`MergeCustom` (entity `lead`), `contact.NormaliseTags`; a target pipeline is
  checked as lead.create checks it. A deal goes through `deal.Create`, relationships through
  `contact.EnsureRelationship`; raising an existing relationship's basis locks it and writes it with the
  generated `UpdateRelationship` (status, owner, tags and custom unchanged, the version bumped).
- The contact-basis rule is a pure function, `capture.MergeBasis`, property-tested.
- The answer is ids only, so a capture token learns nothing of the records it matched.
- Captures of one subject into one line take an advisory lock (`LockCaptureKey`) before looking for the
  open lead, so captures at the same moment open one lead.

## Alternatives turned down

- An exported in-transaction `lead.Create` with attribution and consent: the right home in the long run,
  but package `lead` is outside this task; a follow-up can move capture onto it.
- Running `lead.create` as a nested command: the layer writes one event per command, and nesting would
  write two or bypass the layer.
- Answering the full lead, person and organisation: a token would read the CRM's data on people it
  matches by email.
