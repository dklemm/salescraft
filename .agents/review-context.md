# Review context

This project's specifics for each review lens. The checklists (the discipline plugin's reviewer agents) are generic; each
reviewer reads its lens's section here first. Keep each section short: facts a
reviewer needs (paths, commands, sizes, rules), not explanations. Paths marked "planned" don't exist
yet; the build task that creates them updates this file.

**Project:** a multi-tenant, AI-native CRM: Go server (one binary: REST, MCP, ingest, jobs) + Postgres
with row-level security + React SPA; external agents are first-class API users.

## security

- docs/SPEC.md: "Roles and permissions", "Agents", "Outreach rules", "Security and privacy".
- Tenancy: every tenant table has `workspace_id`, RLS `ENABLE` + `FORCE` and the standard policy; all access
  goes through the tenant transaction helper (planned: `server/internal/store`); composite
  `(workspace_id, id)` foreign keys; IDs from one workspace are never accepted for another; every tenant
  table has a cross-tenant isolation test.
- Authorisation happens only in the command layer (planned: `server/internal/command`): role, access per
  business line, agent policy (auto/propose/deny), the agent denylist, outreach rules. Adapters (REST,
  MCP, ingest) authenticate and nothing else.
- Credentials: session cookies (HTTP-only), API tokens (stored hashed, scoped, expiring), OAuth 2.1 for
  MCP clients, HMAC-signed ingest with a replay window. Tokens scoped to `capture` can do nothing else.
- Agents and agent-readable text are untrusted (see "ai").

## behaviour

- Where mistakes cost most: tenant isolation; agent policy and the approval queue (a `propose` command
  must never run without approval); outreach rules (stricter country wins, unverified countries denied,
  DE/AT/CH cold email always denied, overrides only by people, with a reason); deal values per motion
  type and money; lead/person dedupe and merge; erasure redacting event payloads.

## tests

- Planned commands: `cd server && go test -race -cover ./...`; `cd web && npm run test:coverage`.
- Property and fuzz tests: `pgregory.net/rapid` and `testing.F` (Go), `fast-check` (TypeScript), for
  deal value arithmetic, outreach rule resolution, ingest signature checks, CSV import parsing.
- Real services: Postgres and Mailpit through testcontainers-go, from one shared test helper package
  (planned: `server/internal/testutil`); never mocked.
- Every tenant table has a cross-tenant isolation test; every command has a test per adapter (E11).
- Spec rules: every `R-x.y.z` rule in docs/SPEC.md is named by a test (`discipline spec-rules`).

## architecture

- **Layers and what each may import** (planned, `server/internal/`): `domain/*` pure logic, no IO;
  `command` the command layer (authorisation, policy, outreach rules, validation, transaction, event);
  `query` read models and analysis tools; `store` migrations, sqlc queries, tenant transaction helper;
  adapters `httpapi`, `mcp`, `ingest` (thin, no SQL, no business rules); `jobs` River workers; `app`
  composes everything. The web app reaches the server only through the generated client. `cli/` never
  imports `server/`.
- **Invariants:** money as integer minor units plus currency, never float; every write is a command
  with exactly one event; the OpenAPI spec and the MCP tool schemas come from the same Go definitions.

## duplication

- `npx --yes jscpd@4 --config .jscpd.json --reporters console` (planned, added with the first code).
- Shared helpers (planned): `server/internal/testutil`, `server/internal/store`, `web/src/api`.
- Paths: `server/`, `web/src/`, `cli/`.

## simplicity

- **Seams kept on purpose:** the command layer between adapters and the store (REST, MCP and UI parity,
  E11); outreach rules as data (new jurisdictions without code); motion types as a closed set in the
  domain (a new motion is a code change, on purpose).
- **Shared machinery to use instead of re-building:** huma for validation and OpenAPI, sqlc for queries,
  River for jobs and retries, TanStack Query for client caching.

## performance

- Planned: `go test -run=^$ -bench=. ./internal/<pkg>/`; k6 for the API later.
- Expected sizes: up to 1,000 workspaces on one server; per workspace up to 50,000 people, 10,000
  organisations, 5,000 open deals, 1M events; ingest bursts of 50 events/s; API p95 under 300 ms;
  the pipeline board for 500 open deals renders under 1 s.
- Hot spots: the pipeline board query, analysis tools over the event log, the `query` tool (statement
  timeout and row limit), ingest matching.

## supply-chain

- `govulncheck ./...` (server, cli), `npm audit --omit=dev --audit-level=high` (web).
- Ecosystems: Go modules (`server/go.mod`, `cli/go.mod`), npm (`web/package.json`, `package-lock.json`),
  container images (Dockerfile, Compose), GitHub Actions pinned by commit, tools in `mise.toml`.
- npm installs with `ignore-scripts=true` unless a package is allow-listed.
- Licence undecided (open source, open core or closed): flag AGPL, SSPL, BUSL and unlicensed
  dependencies until it is decided.
- Published: the server image to GHCR; later the CLI binaries.

## contracts

- `oasdiff breaking <main's api/openapi.yaml> api/openapi.yaml` in the gate (planned).
- `api/openapi.yaml`: generated from the Go command and query definitions (huma); implemented by the
  server; consumed by the web app (generated client in `web/src/api/`), the CLI, and third parties.
- MCP tool schemas: generated from the same definitions; consumed by external agents.
- Ingest (`/ingest/v1/events`) and `capture`: consumed by customers' products and websites, which upgrade
  on their own schedule: `/v1` changes only compatibly.

## ai

- The product calls no models. This lens covers the agent-facing surface: MCP tools and REST used by
  external agents (Claude Code, cloud agents, self-hosted agents).
- Check: every tool goes through the command layer's authorisation and agent policy; the denylist holds;
  `propose` commands only create Proposals; outreach rules apply to agents with no override.
- Prompt injection through stored data: form fields, notes, ingest properties, names and emails can carry
  instructions; tools return them as data (clearly delimited fields), and nothing in stored text can
  change permissions, policy or the target of a command.
- The `query` tool: read-only role, RLS, curated views only, statement timeout, row limit.
- Data agents may receive: only what the agent's role and business-line access allow; never credentials.

## localisation

- Locales: en-US (default), en-GB, de-CH, de-DE, fr, es, it, sv, fi, nb, nl, da.
- Catalogues (planned): `web/src/i18n/locales/<locale>/*.json` (ICU messages); server-side texts for
  emails in `server/internal/i18n/locales/<locale>.json`.
- Register: formal German (Sie) and French (vous); informal for es, it, sv, fi, nb, nl, da (product-UI
  norm); de-CH uses "ss", never "ß"; en-GB spelling distinct from en-US.
- Formats (dates, numbers, money) through `Intl`, never hand-built. API error details for machines
  (codes) stay English; messages shown to people are translated.
