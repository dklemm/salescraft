---
title: Foundation (server, web, tenancy, auth, command layer)
status: accepted             # proposal | accepted | building | built | dropped
date: 2026-12-14
area: [architecture, tenancy]
decisions: [docs/decisions/2026-12-14-foundation-answers-workspace-creation-email-routing-mfa-line.md]  # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

Wille Faler, 2026-12-14: build the CRM specified in docs/SPEC.md following the discipline process ("can
we run the discipline build and verify loops now in sequence so we follow the process?"). This is the
first of the v0.1.0 proposals (STATUS.md roadmap item 2): the foundation every later feature stands on.
The next proposals, in order: CRM core (business lines, pipelines, people, leads, deals, board,
activities, custom fields), then agents (MCP, policy, proposals, insights, analysis, outreach rules),
then inbound (capture, ingest, CSV import, prospect lists) and reports.

## Summary

- A Go server (`server/`, one binary `crmd`) with config, JSON logs, OpenTelemetry, `/healthz`, and its
  lint and test targets in the gate.
- Postgres access: goose migrations, sqlc queries, one tenant transaction helper that sets the workspace
  for row-level security, and a testcontainers test harness with a cross-tenant isolation check.
- The **command layer** (spec §3.12): typed commands, an actor (user or agent), authorisation, one
  transaction per command writing exactly one event, idempotency keys, optimistic concurrency; commands
  exposed over REST by huma, with the OpenAPI spec generated to `api/openapi.yaml` and a
  breaking-change check in the gate.
- Workspaces, users, memberships and roles (spec §2, §3.1) as the first commands, with **access per
  business line** on memberships and invites (all lines, or a chosen set): Wille, 2026-12-14, "we should
  probably allow inviting users restrictively, such that they only have access to one product line etc,
  or multiple, or all." Business lines exist here only as a minimal table (id, name); the CRM core
  proposal adds the rest.
- Auth: passwords (argon2id), sessions in HTTP-only cookies, invites by email (SMTP), the first owner
  created by a `crmd` admin command.
- A React SPA (`web/`): strict TypeScript, generated client, i18next with the 12 locales, login, accept
  invite, and an empty workspace shell; embedded in the binary.
- Deployment: Dockerfile, Compose for crmd + Postgres, the site block for the shared Caddy, CI with
  Docker for the tests.
- Effort: about 7 tasks, roughly 5–6.5 days of agent build time; built in the order of §6.

## Assumptions

Each is also a question in §Q; the recommended option is what will be built unless answered otherwise.

- No public self-serve signup in v0.1; workspaces are created by an admin command (Q1).
- Invites and password resets need email, so SMTP is in this proposal (Q2).
- Workspace resolved from the subdomain when hosted; a single-workspace mode for self-hosting (Q3).
- No MFA in v0.1 (Q4).
- Access is per business line, not per product (Q5); "all lines" includes lines created later (Q6).

## Purpose fit

Serves every success measure indirectly: the command layer is what makes people and agents equal
(E11, the first success measure), and tenancy and auth are prerequisites for the team using it daily and
for selling it later (D1). Touches no non-goal.

## 1. Current state

No code. The repository holds the spec (docs/SPEC.md), the discipline setup, `Makefile` (gate runs
`discipline check` only), `mise.toml`, `.github/workflows/check.yml`, and review units planned for this
layout (`.claude/review/units.json`).

## 2. Requirements and sources

- Password hashing: argon2id with the OWASP-recommended parameters (OWASP Password Storage Cheat Sheet)
  **(verify)** current parameters before step 5.
- Cookies: `HttpOnly`, `Secure`, `SameSite=Lax`; CSRF protection for cookie-authenticated writes (OWASP
  CSRF Prevention Cheat Sheet) **(verify)**.
- Postgres row-level security with `FORCE ROW LEVEL SECURITY` so the table owner is subject to it too
  (PostgreSQL docs, "Row Security Policies") **(verify)** against the Postgres version chosen.
- Personal data (names, emails) of users: GDPR applies; no personal data in logs or traces (CLAUDE.md).

## 3. Design

**Layout** *(convention)*: `server/` per spec §4.3 and review-context "architecture": `cmd/crmd`,
`internal/{app,config,command,query,store,auth,httpapi,domain,testutil,i18n}`.

**Data model** (goose migrations, all tenant tables with `workspace_id`, RLS `ENABLE` + `FORCE`, a standard
policy on `current_setting('app.workspace_id')`):
- `workspaces` (id, slug, name, default locale, created_at).
- `users` (global: id, email unique, name, password hash, locale) — not a tenant table; access only
  through the auth package.
- `business_lines` (workspace_id, id, name, version): minimal here; the CRM core proposal adds the rest.
- `memberships` (workspace_id, user_id, role `owner|admin|member`, `all_lines` boolean, version) and
  `membership_lines` (workspace_id, membership_id, business_line_id) for a chosen set.
- `invites` (workspace_id, email, role, `all_lines`, chosen business lines, token hash, expires_at,
  accepted_at).
- `sessions` (id hash, user_id, workspace_id, expires_at, last_seen).
- `events` (workspace_id, id UUIDv7, actor kind and id, approved_by, command, arguments jsonb, entity
  refs, result, occurred_at) — append-only: no UPDATE/DELETE grants for the app role, except the future
  privacy redaction (§3.15), which gets its own role then.
- `idempotency_keys` (workspace_id, actor, key, command, result, created_at; expire after 24 h).

**Command layer**: a command is a Go type with a name, an input struct (validated by huma's schema tags),
a required permission, and a handler run inside the tenant transaction. `command.Run(ctx, actor, cmd)`:
authenticate → authorise (role and business-line access; agent policy and outreach rules plug in here
later as steps) →
idempotency check → handler → write event → commit. Handlers never write events themselves; the layer
does. Records carry `version`; updates take the expected version and fail with a conflict on mismatch.
REST adapter: each command registered with huma becomes `POST /v1/<resource>/<command>` (or the usual
verbs, *(convention)* decided in step 3), producing `api/openapi.yaml` via `make gen`. Errors:
problem+json with stable codes. MCP adapter comes in the agents proposal, built on the same registry.

**Auth**: email + password; session cookie; CSRF token for cookie-authenticated writes; login rate limit
per IP and per email; invite links single-use, expiring in 7 days *(convention)*; password reset by email
link. `crmd admin create-workspace --slug --owner-email` prints a one-time link to set the owner's
password.

**Web**: Vite + React + strict TypeScript, ESLint strict-type-checked, Vitest, openapi-typescript +
openapi-fetch client in `web/src/api/generated` (by `make gen`), TanStack Query, i18next with ICU and 12
locale catalogues (English written; the other 11 translated per CLAUDE.md, reviewed by the localisation
lens), Radix primitives. Screens: login, accept invite, set password, reset password, workspace shell
(empty home, user menu, locale switch).

**Observability**: slog JSON with trace ids; OpenTelemetry SDK, OTLP exporter configured by env, off when
unset; HTTP server and pgx instrumented.

**Deployment**: multi-stage Dockerfile (Node build → Go build → distroless), `deploy/compose.yml` (crmd,
postgres, external network `edge`), `deploy/caddy/crm.caddy` site block, `deploy/README.md`.

## 4. Options considered

- **Tenant isolation in the app only (WHERE clauses):** turned down; RLS makes a missed filter safe (spec §4.4).
- **Schema per tenant / database per tenant:** turned down for now: migrations × tenants, and 1,000
  workspaces per server is well within one schema with RLS.
- **External auth provider (Ory, Zitadel, Auth0):** turned down for v0.1: one more service or a third
  party holding user data (S2); OIDC/SSO comes later (spec §7).
- **gRPC or GraphQL instead of REST/OpenAPI:** turned down: MCP and third parties want plain HTTP + JSON,
  and OpenAPI is the contract source (D6, E2).

## 5. Tests and verification

- Go unit tests per package; property tests (rapid) for the command pipeline's idempotency and version
  checks, and fuzz tests for token and cookie parsing.
- Real Postgres and Mailpit via testcontainers (one shared container, template database per migration
  hash, a clone per test).
- A cross-tenant isolation test for every tenant table, generated from the migrations' table list so a
  new table without one fails.
- Property tests that a member restricted to some lines never sees a record of another line, through
  any query.
- A test that every registered command appears in `api/openapi.yaml` (the start of the E11 parity test).
- Web: Vitest for components and the client; translation catalogue parity (keys and ICU placeholders)
  across the 12 locales.
- Smoke (`make smoke`, added in step 7): build the image, start Compose, create a workspace, set the owner
  password, log in, invite a member, accept through Mailpit, check isolation between two workspaces.
- Gate (`make check`): golangci-lint, `go test -race` with coverage, sqlc diff, generated OpenAPI and TS
  client current, oasdiff breaking, govulncheck, ESLint + tsc, Vitest with coverage, npm audit, jscpd,
  discipline check.

## 6. Build steps

| # | Step | Estimate |
|---|---|---|
| 1 | Server skeleton: Go module, `crmd` with config, slog + OpenTelemetry, `/healthz`, golangci-lint, `go test -race` with coverage gate, Makefile targets | 0.5 day |
| 2 | Store: Postgres via pgx, goose migrations, sqlc, tenant transaction helper with RLS, testcontainers harness, isolation-test generator | 1 day |
| 3 | Command layer and event log: registry, actor, authorisation step, idempotency, versions, events; huma REST adapter; `make gen` → `api/openapi.yaml`; oasdiff in the gate | 1 day |
| 4 | Workspaces, users, memberships, roles and business-line access (minimal business lines, membership access, change-access command, a line-access check in the authorisation step), with isolation tests; `crmd admin create-workspace` | 1 day |
| 5 | Auth: passwords, sessions, CSRF, login rate limits, invites carrying role and line access, password reset by SMTP (Mailpit in tests) | 1 day |
| 6 | Web: Vite/React/TS skeleton, lint and tests in the gate, generated client, i18next with 12 locales, login / invite (with role and line access) / reset screens, members page, workspace shell; embedded in `crmd` | 1–1.5 days |
| 7 | Deployment: Dockerfile, Compose, Caddy site block, CI with Docker, `make smoke` | 0.5 day |

## Q. Questions for the user

1. **How are workspaces created in v0.1?** Options: (a) by an admin command on the server (`crmd admin
   create-workspace`), no public signup until you sell it *(recommended)*, (b) public self-serve signup now.
2. **Email for invites and password resets?** Options: (a) SMTP in this proposal, Mailpit in tests
   *(recommended)*, (b) no email in v0.1: invite and reset links are shown to the admin to pass on.
3. **How is the workspace chosen on a request?** Options: (a) from the subdomain when hosted, plus a
   single-workspace mode for self-hosting set by config *(recommended)*, (b) from the path (`/w/<slug>/…`)
   everywhere, no wildcard certificate needed.
4. **MFA in v0.1?** Options: (a) not in v0.1; TOTP with OIDC/SSO later *(recommended)*, (b) TOTP now.

5. **What can access be restricted by?** Options: (a) business line; products sit inside a line, so
   per-product access means a line per product *(recommended)*, (b) business line and product.
6. **Does "all lines" include lines created later?** Options: (a) yes; "all" is a setting, not a list
   *(recommended)*, (b) no; access is always an explicit list, and new lines are granted by hand.

## Q-a. Answers

Wille Faler, 2026-12-14: "accept with recommendations, just build it all and verify."
1. (a) workspaces created by `crmd admin create-workspace`; no public signup in v0.1.
2. (a) SMTP for invites and password resets; Mailpit in tests.
3. (a) workspace from the subdomain when hosted; single-workspace mode for self-hosting by config.
4. (a) no MFA in v0.1.
5. (a) access restricted by business line only.
6. (a) "all lines" is a setting and includes lines created later.

## Built
