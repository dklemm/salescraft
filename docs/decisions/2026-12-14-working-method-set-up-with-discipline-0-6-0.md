---
title: Working method set up with discipline 0.6.0
date: 2026-12-14
kind: technical              # product | technical
decided-by: together         # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["4", "6"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

"Can we initialise the discipline plugin we have installed?" (2026-12-14). Bootstrap batches answered by
Wille Faler the same day.

## Decision

**Profile** (`.agents/profile.json`): kinds `web-app`, `backend-service`, `public-api`; 12 locales (en-US,
en-GB, de-CH, de-DE, fr, es, it, sv, fi, nb, nl, da); interfaces `frontend-backend`, `public-api`;
performance `normal`; personal data and several tenants' data; spec rules pinned by tests in
`server/**/*_test.go` and `web/**/*.test.ts(x)`; the product calls no models.

**Lenses:** all 11 on. `ai` is on by override although the product calls no models: its main API users
are external agents, so tool permissions, server-enforced policy and prompt injection through stored CRM
data need that lens. `localisation` is on for the 12 locales; `contracts` for the generated client and
the public API.

**Stack, part by part:**
- **Server: Go**, chi + huma, pgx + sqlc, goose, River, the official Go MCP SDK, one binary with the SPA
  embedded. S1 (the team's choice and the product shape), S2 (one deployable, Postgres also as the queue),
  S3 (static types; huma derives OpenAPI from Go types), S7 for E2 (one source for REST and MCP schemas)
  and E3 (sqlc keeps SQL and its constraints visible).
- **Web: React + Vite + strict TypeScript**, client generated from OpenAPI (openapi-typescript +
  openapi-fetch), TanStack Query, dnd-kit, i18next (ICU), Radix. S1, S3, S7 for E2 (generated client) and
  E8 (accessible primitives, ICU plurals for 12 locales).
- **Data: Postgres** with row-level security, also the job queue and event log. S2, S6 (SQL), S7 for E3.
- **Tests:** real Postgres and Mailpit through testcontainers-go (E5); rapid/testing.F and fast-check.
- **Contracts:** OpenAPI generated and committed; `oasdiff breaking` against main in the gate; `/v1`.
- **CI and shipping:** GitHub Actions running `make check`, actions pinned by commit; image to GHCR;
  Docker Compose on a VPS behind a shared Caddy (see the shared Caddy decision). S5.
- **Tool versions:** `mise.toml` (Go 1.27.5, Node 26.15.0, Python 3.12, uv 0.13.15), used by CI. S5, E6.
- **Observability:** slog JSON + OpenTelemetry over OTLP to a configurable endpoint; where it goes is
  decided at the first deployment. E9.

**Working:** agents commit as Wille Faler (no `Co-Authored-By`), the user pushes; one commit per task;
agents may run the review loop (8 units per run) and the build loop on accepted proposals (8 tasks per
run) without asking. Wille answers product and review questions.

**Gate:** `make check`, which for now runs only `discipline check` (pinned to v0.6.0); each build task that
adds a part adds its targets.

## Alternatives turned down

- **Next.js / server-rendered TypeScript backend:** two server runtimes (S2); the Go binary serves the SPA.
- **Redis for jobs:** one more service (S2); River uses Postgres.
- **An ORM instead of sqlc:** hides SQL and RLS behaviour (E3).
- **Hand-written OpenAPI:** two sources of truth with the Go code (E2).
- **Pinning in `.rig.yml` only:** it pins "lts"/"latest", not exact versions, and CI can't read it.

## Conventions taken during the build

- Review units are planned for the layout in docs/SPEC.md §4.3; refine them when code lands.
