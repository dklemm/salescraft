---
title: 'Store: Postgres, goose migrations, sqlc, tenant transaction helper with RLS, testcontainers harness, isolation-test generator'
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/, Makefile, .github/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/01]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [3.1, 4.4]             # the docs/SPEC.md section(s)
acceptance: [server/internal/store/tenant_test.go, server/internal/store/isolation_test.go, server/internal/store/migrations_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T13:24:17.634Z'
base: 0a80b9fbfdcce6034739801e78a94120083a2ed2
built: '2026-12-14T13:43:35.001Z'
built-tree: 50332c59a4d3bbcb479472f46d4765f8be0f6a6c
units: [dependencies, infra, server-core, server-tenancy-auth]
blocked-by:
---

## Brief

Step 2 of the foundation proposal: database access and tenant isolation (spec §4.4, D1).

- pgx v5 pool in `server/internal/store`; goose migrations embedded from `server/migrations/` (numbered
  1..n without gaps), run on `crmd serve` start (forward only) and by `crmd admin migrate`.
- Two database roles: the migration owner and the app role `crm_app` (no BYPASSRLS, not table owner).
  The app connects as `crm_app`.
- Standard RLS pattern for every tenant table: `workspace_id uuid not null`, `ALTER TABLE … ENABLE ROW
  LEVEL SECURITY; … FORCE ROW LEVEL SECURITY;` and policy `USING (workspace_id =
  current_setting('app.workspace_id')::uuid) WITH CHECK (same)`. Composite `(workspace_id, id)` keys for
  foreign keys between tenant tables.
- `store.WithTenant(ctx, workspaceID, fn func(q *db.Queries, tx pgx.Tx) error) error`: begins a
  transaction, `SET LOCAL app.workspace_id`, runs fn, commits or rolls back. `store.WithGlobal` only for
  the few global tables (users, sessions lookup); it never touches tenant tables (a test proves it).
- sqlc config `server/sqlc.yaml`, queries in `server/internal/store/queries/*.sql`, output in
  `server/internal/store/db/` (generated, excluded from review). `make gen` target runs sqlc; `lint-server`
  runs `sqlc diff` (or regenerate + `git diff --exit-code`).
- First migration: the `workspaces` table (id uuid v7 generated in Go, slug unique, name, default_locale,
  created_at) and a helper function/convention for the RLS policy. Workspaces itself: RLS by `id`.
- `server/internal/testutil`: testcontainers-go Postgres (pinned image digest of the latest stable
  Postgres), one shared container per test run, a template database per migration hash, a fresh clone per
  test; `testutil.NewDB(t)` returns a pool as `crm_app` and one as owner.
- Isolation-test generator: a test that lists every table with a `workspace_id` column from the catalog
  and, for each, inserts rows for two workspaces (via a registered fixture per table; a table without a
  registered fixture fails the test) and asserts that `WithTenant(A)` sees and can write only A's rows.

Read first: CLAUDE.md (rules), docs/SPEC.md §4 (architecture), docs/proposals/foundation.md (§3 design,
§5 tests), .agents/review-context.md ("architecture", "tests"). Tool versions from mise.toml. Docker is the
host's rootless daemon (see .agents/ENVIRONMENT.md): if test containers' ports are unreachable from the
sandbox, record it in ENVIRONMENT.md "Gotchas" and add a `make test-server-docker` runner as described
in /discipline:stack's go-react-postgres example. Check every new dependency (maintained, licence not
AGPL/SSPL/BUSL) and pin it. Keep `make check` green; never weaken lint.

## Tests

- `tenant_test.go`: WithTenant commits and rolls back; without `app.workspace_id` set, tenant tables
  return nothing and inserts fail; the app role cannot disable RLS.
- `isolation_test.go`: the generator above, over every tenant table.
- `migrations_test.go`: migration numbers 1..n without gaps; migrate up on an empty database works twice
  (idempotent start).

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

Conventions taken without asking (technical, recorded in docs/decisions/2026-12-14-database-roles-*,
-sqlc-pinned-*, -test-postgres-*):

- `WithTenant`/`WithGlobal` are methods of `*store.Store` (which holds the `crm_app` pool), taking a
  `store.TxFunc` `func(q *db.Queries, tx pgx.Tx) error`; `store.Open` verifies the role, `store.Migrate`
  runs goose with a Postgres session lock.
- RLS helpers in migration 1: `app_current_workspace()` (NULL when unset or empty) and the procedure
  `app_enable_tenant_rls(table, key_column)`; the policy is named `tenant_isolation`.
- sqlc pinned as a `go tool` in `server/tools/go.mod`; `make gen`; `make lint-server` runs `sqlc vet` and
  `sqlc diff`; the generated package is left out of the coverage gate.
- Test Postgres `postgres:19.0-alpine3.25` by digest; one container per run (per image when Ryuk is
  disabled, as in the sandbox); the harness dials the container's network address when published ports
  are unreachable (the sandbox is a Podman container), so no `make test-server-docker` runner was needed.
- The isolation generator also fails on a table that has no `workspace_id` and is not declared in
  `globalTables`, and checks that each tenant table has exactly the standard policy.
- `/readyz` checks the database; `crmd serve` exits 1 with the one error log "database not ready" when
  migration or connection fails.

Assumptions (reported to the workflow for docs/assumptions/foundation.md):

- A second URL, `CRM_DATABASE_OWNER_URL`, for the migration owner (required).
- The deployment creates `crm_app` before the first migration; migrations never create roles.
- `workspaces.default_locale` is one of the 12 locales of §5.2, default `en-US`.
- The app role may not delete workspaces (SELECT, INSERT, UPDATE only).
