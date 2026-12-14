---
title: sqlc pinned as a go tool in its own tools module; goose embedded; otelpgx for pgx traces
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["4.2", "4.4"]  # the docs/SPEC.md section(s)
tests: [server/internal/store/migrations_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/02          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/02: sqlc for queries, goose for migrations (spec §4.2), `make gen` running sqlc and the
gate checking the generated code is current. The task may change `server/`, `Makefile` and
`.github/`, not `mise.toml`.

## Decision

- **sqlc v1.31.1 is a `tool` directive in `server/tools/go.mod`**, a module of its own, run as
  `go tool -modfile=tools/go.mod sqlc` (`make gen`, and `sqlc vet` + `sqlc diff` in `make lint-server`).
  go.sum pins it by checksum; its many dependencies stay out of the server's module graph, and
  `./...` from `server/` does not include the tools module. It builds with cgo (libpg_query), about 20 s
  on a cold cache. Because the gate builds and runs it, `make vuln-server` scans it too (`govulncheck
  github.com/sqlc-dev/sqlc/cmd/sqlc` in `server/tools`; review finding infra#1); its first scan found
  golang.org/x/net, x/text and grpc behind their fixes, raised to the server's versions.
- **goose v3 (library, Provider API)** with the migrations embedded from `server/migrations/`
  (`NNNNN_name.sql`, forward only, no Down sections), a Postgres session lock so concurrent starts
  migrate once (a waiting start polls it every second for up to 5 minutes; goose's default polls every
  5 s). No goose CLI.
- **sqlc maps `uuid` to `github.com/google/uuid.UUID` and `timestamptz` to `time.Time`.** UUIDv7 ids
  come from `uuid.NewV7`.
- **otelpgx v0.14.0** traces pgx queries with crmd's tracer provider (connection details left out of
  span attributes).
- The generated package `internal/store/db` is excluded from the per-package coverage gate (it has no
  tests of its own; the store's tests exercise it) and from review (`globalExclude`).

## Alternatives turned down

- **sqlc from mise (prebuilt binary):** no cgo build, but `mise.toml` is outside this task's paths;
  worth switching to if the cgo build becomes a CI cost.
- **sqlc as a tool in `server/go.mod`:** pulls sqlc's dependencies (MySQL driver, CEL, ANTLR, ...) into
  the server's module graph and its `go mod verify`.
- **golang-migrate, Atlas:** spec §4.2 names goose; goose embeds plain SQL files with no extra service.
- **pgtype.UUID / pgtype.Timestamptz (sqlc defaults):** clumsier for callers; the overrides keep
  generated types plain Go.
