---
title: Database roles created by a one-shot db-init Compose service
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.4", "4.6"]         # the docs/SPEC.md section(s)
tests: [scripts/smoke.sh]    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/07          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building the deployment (task foundation/07). docs/SPEC.md §4.4 says the deployment creates the app role
`crm_app` before the first migration, and migration 1 refuses to run without it; the spec does not say
how the deployment does it.

## Decision

`deploy/compose.yml` has a service `db-init` (the Postgres image, `psql` as the cluster superuser) that
runs at every `up`, after Postgres is healthy and before crmd starts (crmd depends on it completing
successfully). Idempotently it creates the roles `crm_owner` (the migration owner) and `crm_app` (the app
role), both `LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB`, sets their passwords from
`deploy/.env`, and creates the database `crm` owned by `crm_owner`. The superuser (`POSTGRES_PASSWORD`)
is used only by db-init, backups and restores. The same roles as the test harness creates
(`server/internal/testutil`), so tests and deployment run migrations under the same conditions.

## Alternatives turned down

- **An init script in `/docker-entrypoint-initdb.d`:** runs only when the data directory is first
  created, so a password changed in `.env` never reaches Postgres, and it needs a bind mount (which a
  rootless or remote Docker daemon resolves against its own filesystem).
- **The superuser `postgres` as the migration owner:** works, but a superuser owner is not what the test
  harness migrates as, and crmd would hold superuser credentials for nothing.
- **crmd creating the roles itself:** crmd would need superuser credentials at every start.
