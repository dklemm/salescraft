---
title: Custom field validator checks references through a Refs lookup the contacts feature provides
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm, architecture]    # one or two of the spec's areas, e.g. invoicing
spec: ['§3.8']               # the docs/SPEC.md section(s)
tests: [server/internal/customfield/validate_test.go, server/internal/customfield/validate_property_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/03            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/03 builds the custom field validator (docs/proposals/crm-core.md §3.2): `person_ref` and
`org_ref` values must name a person or organisation that exists and is not deleted. People and
organisations arrive with crm-core/04, which owns `server/internal/contact/`; this step has no tables
to check against.

## Decision

`customfield.Validate(ctx, defs, record, raw, mode, refs)` is pure except for one dependency, `refs
customfield.Refs` (`Missing(ctx, kind, ids) ([]uuid.UUID, error)`), which returns the ids that are not
live records of the kind in the transaction's workspace. The validator collects every reference value
of a write and asks once per kind; a missing record is a reason like any other. The contacts feature
implements `Refs` over its tables in the command's transaction and passes it in. `Normalise(def, raw)`
checks one value alone (its form), so the per-type rules are tested without a database. Validate with a
reference value and no `Refs` is an error of the caller (500), not the client's.

## Alternatives turned down

- **The validator querying people and organisations itself:** customfield would depend on the
  contacts tables and their rules (deleted, merged), which belong to that feature, and this step could
  not build or test it before they exist.
- **Leaving reference types out until contacts exist:** the step's brief asks for all eleven types;
  crm-core/04 would then have to edit this package, outside its paths.
- **One query per reference value:** a record with several references would cost a round trip each.

## Conventions taken during the build

- The definitions are loaded with `customfield.Defs(ctx, q, workspace, entityType)`, archived fields
  included, so a write to an archived field is refused with a reason rather than as an unknown key.
