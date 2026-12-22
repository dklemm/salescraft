---
title: Migration 28 is edited in place to read the query-tool setting; the setting reaches it as a session setting
date: 2026-12-20
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [operations, agents/analysis] # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.4] # the docs/SPEC.md section(s)
tests: [server/internal/store/role_test.go, server/cmd/crmd/main_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: managed-postgres/01 # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building task managed-postgres/01
(docs/decisions/2026-12-20-the-query-tool-can-be-switched-off-for-a-postgres-without-a-.md): with
`CRM_QUERY_TOOL=off`, migration 28 must not refuse a database whose query role no superuser made safe.
The migration is SQL run by goose, and has to learn the choice from somewhere.

## Decision

- Migration 28's refusal gained one condition, in place: when the session setting `crm.query_tool`
  is `off`, it is skipped for the session functions the query role may still call, and still raised
  for a missing or misconfigured role (assumed 2026-12-22, not confirmed;
  docs/assumptions/managed-postgres.md#a3). Nothing else in the migration changed.
- `store.Migrate` with `store.WithoutQueryTool()` sets that setting with `SET` on each of its
  connections right after connecting (`stdlib.OptionAfterConnect`). Without the option nothing is set,
  and `current_setting('crm.query_tool', true)` is NULL, which is not `off`.
- Editing an applied migration is safe here: goose records versions, not contents, so a database that
  already ran 28 is untouched, and a new one gets the same objects either way. No release has shipped
  migration 28 yet (README "Releases").

## Alternatives turned down

- **A migration 31 that drops the check:** 28 would still refuse first, so a database without a
  superuser never reaches 31.
- **The setting as a startup parameter of the connection (pgx `RuntimeParams`):** connection poolers
  in front of a managed Postgres refuse startup parameters they don't know.
- **`ALTER DATABASE ... SET crm.query_tool`:** it would outlive the choice: a server later started
  with the tool on would find the database still saying off, and it asks the operator for one more
  step by hand.
- **A Go migration for 28:** the views and grants are SQL; moving them into Go to pass one flag is more
  code for the same effect (E1).
