---
title: 'CSV import applies rows through crm-core''s per-record entry points'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.9.10]                     # the docs/SPEC.md section(s)
tests: [server/internal/csvimport/commands_test.go (TestImportOfTheLargestFile)]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/09             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/09: `import.run` applies up to 10,000 rows in one transaction; crm-core's rules (normalisation, matching, owners, relationships, custom field validation) apply to imported records as to any other.

## Decision

The run reads what the plan needs in a few set queries (people by email, organisations by domain, relationships, open leads), plans purely, then applies each row through the exported in-transaction entry points (`contact.MatchOrCreatePerson`, `MatchOrCreateOrganisation`, `EnsureRelationship`; for matched records `ApplyPersonChange` and `ChangeOrganisation`, which run `person.update`, `person.link_organisation` and `organisation.update` with their limits and locks; review finding server-inbound#6 replaced the hand-written updates the first build had, and review finding delta1#1 merged a matched person's field, phone and organisation changes into one pass that locks and writes the person once and reads nothing back) and one lead insert per row, as decided for leads (2026-12-15 "Leads reach crm-core through exported in-transaction entry points"). A 10,000-row people import runs in about 20 s including its container start-up (TestImportOfTheLargestFile); a leads import with organisations, relationships and leads took about 43 s in the sandbox. An overwrite import of 10,000 existing people with phone and domain columns runs in about 30 s including the import that creates them (TestOverwriteImportOfTheLargestFile).

## Alternatives turned down

- Bulk `INSERT … SELECT unnest(...)` of people, organisations and relationships: about 10 times faster, but it copies crm-core's normalisation and matching into the import, which the earlier decision turned down.
- A background job per import: the run would no longer be one transaction with one event, and the result would need polling; left for when real files show the time matters.
