---
title: 'Test Postgres: one container reused by name, template per migration hash, container address when published ports are unreachable'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["4.4"]  # the docs/SPEC.md section(s)
tests: [server/internal/testutil/postgres_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/02          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/02: testcontainers-go Postgres, one shared container per test run, a template database
per migration hash, a fresh clone per test; the brief asks to check whether container ports are reachable
from the agent sandbox and, if not, to add a `make test-server-docker` runner.

## Decision

- **Image** `postgres:19.0-alpine3.25` pinned by its index digest (the latest stable Postgres on
  2026-12-14), started with fsync, synchronous commit and full-page writes off.
- **One container per run:** reused by name `crm-test-postgres-<testcontainers session id>`, shared by the
  run's package test binaries and removed by Ryuk at the end. Where Ryuk is disabled
  (`TESTCONTAINERS_RYUK_DISABLED`, as in the agent sandbox), the name is `crm-test-postgres-<digest
  prefix>` instead, so every run reuses one container rather than leaving one behind each time.
- **Ryuk pinned too** (review finding dependencies#1): testcontainers-go starts its reaper
  `testcontainers/ryuk:<tag>` by tag, with the Docker socket mounted, and v0.45.0 has no setting for its
  image. `testutil.RyukImage` pins that tag's index digest; before the container starts, the test setup
  pulls the digest and tags it with the tag testcontainers asks for, so testcontainers finds it locally
  and never pulls by tag. Where a Docker Hub image prefix is configured
  (`TESTCONTAINERS_HUB_IMAGE_NAME_PREFIX` or `hub.image.name.prefix`, read through
  `testcontainers.ReadConfig()`), testcontainers starts `<prefix>/testcontainers/ryuk:<tag>`, so the setup
  pulls the digest from the prefixed repository and tags the prefixed name (review finding delta1#1). It
  fails when testcontainers-go moves to another tag, so the pin cannot lapse.
  Turned down: disabling Ryuk everywhere (would leave containers behind on developer machines), and a
  `docker pull` in the Makefile (a second copy of the pin, and a Docker CLI the tests do not need).
- **Roles** `crm_owner` and `crm_app` are created like a deployment would, under an advisory lock.
- **Template** `tmpl_<hash prefix>` per SHA-256 of the migration files, built as `<name>_building`,
  migrated as the owner, renamed and marked `IS_TEMPLATE`, `ALLOW_CONNECTIONS false`, under an advisory
  lock (other packages may build it at the same moment). Each test gets `CREATE DATABASE t_<random>
  TEMPLATE ...`, dropped with `WITH (FORCE)` at cleanup. `testutil.NewDB(t)` returns pools as `crm_app`
  and as the owner, and both URLs; `testutil.NewEmptyDB(t)` an empty database for migration tests.
- **Address:** the published port when this process can dial it, otherwise the container's own address
  on its network (port 5432). The sandbox runs in a Podman container: published ports are not reachable
  on localhost there, the container network is, and testcontainers detects running in a container only
  by `/.dockerenv`. So no runner container (`make test-server-docker`) is needed.

## Alternatives turned down

- **`make test-server-docker` (the suite in a runner container):** not needed while the container
  network is reachable; it would also duplicate the module and build caches.
- **Relying on `TESTCONTAINERS_HOST_OVERRIDE`:** environment-specific; the dial fallback works with or
  without it.
- **A container per package or per test:** slower by seconds each; templates make clones cheap.
- **Transactions rolled back per test instead of databases:** cannot test commits, migrations or
  several connections.
