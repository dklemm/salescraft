---
title: Merges move rows in place under column-level grants; references rewritten by a SQL function
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm]
spec: ["3.3", "4.4"]
tests: [server/internal/contact/merge_test.go, server/internal/contact/merge_property_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/07
---

## Trigger

Task crm-core/07 builds `person.merge` and `organisation.merge` (R-3.3.8): every reference to the merged
record moves to the survivor, custom reference values are rewritten. `person_emails`, `person_phones`
and `organisation_domains` were insert-and-delete only for the app role (migration 7).

## Decision

- A merge moves rows in place with `UPDATE ... RETURNING` (one statement per kind of row), so the
  answer and the event list what moved. Migration 11 grants the app role `UPDATE` on only the owner
  and position columns of `person_emails`, `person_phones` and `organisation_domains`; an address or
  domain keeps its row (and primary key) as it changes hands.
- Moved addresses, phones and domains go after the survivor's by adding the survivor's highest position
  to theirs.
- `app_rewrite_ref(custom, keys, from, to)` (migration 11) rewrites the reference values of the
  person_ref or org_ref keys of an entity type; the records holding such a value are found first, so
  their lines are checked before anything changes. The survivor's and merged record's own values are
  rewritten in Go with the rest of their fields.
- The two records are locked in id order, and the merged record's addresses or domains take the same
  advisory locks a create takes, so a concurrent create finds them with the survivor.

## Alternatives turned down

- Delete and insert the addresses, phones and domains in Go: two statements per kind, and the rows'
  identity is lost for no gain in safety.
- A table-wide `UPDATE` grant: the app role would also be able to rewrite an address in place, which
  no command does.
- Rewriting reference values in Go for every record: reads and writes every holder's custom object
  one by one.
