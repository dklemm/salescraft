# Assumptions: Foundation (server, web, tenancy, auth, command layer)

Proposal: [docs/proposals/foundation.md](../proposals/foundation.md) · its tasks: `discipline tasks list --proposal foundation`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [x] **A1. Which configuration variables are required at start?** — built (task foundation/01 · server/internal/config/config.go (Load); docs/SPEC.md §4.6 configuration table)
  The brief lists the variables but not which are required. Nothing uses the database, SMTP or session key yet, but the deployment always sets them, and Q2 settled that SMTP is part of v0.1.
  - [ ] CRM_DATABASE_URL, CRM_BASE_DOMAIN, CRM_SMTP_URL and CRM_SESSION_KEY are required now; CRM_HTTP_ADDR defaults to :8080; CRM_SINGLE_WORKSPACE and OTEL_EXPORTER_OTLP_ENDPOINT are optional _(recommended, built)_
  - [ ] Require only what the code uses today (nothing beyond the defaults) and make each required in the task that starts using it
  - [ ] Make SMTP optional, with invites and resets disabled when it is unset
  - [x] Other: "DB password at least. We should also allow email to be piped to stdout/logs if we don't have it configured." (Wille, 2026-12-14) CRM_DATABASE_URL is required; CRM_SMTP_URL is optional: without it, outgoing emails are written to stdout instead of sent, with a warning at start that email is not configured. CRM_SESSION_KEY stays required (sessions can't be signed without it).

- [x] **A2. Is CRM_BASE_DOMAIN required in single-workspace (self-hosting) mode too?** — built (task foundation/01 · server/internal/config/config.go)
  Q3 settled subdomain routing when hosted and a single-workspace mode by config, but not whether a base domain is still needed in that mode.
  - [ ] Yes: it is always required (links in emails and cookies need it), and CRM_SINGLE_WORKSPACE only switches how the workspace is resolved _(recommended, built)_
  - [x] No: exactly one of CRM_BASE_DOMAIN or CRM_SINGLE_WORKSPACE (Wille, 2026-12-14: "no"). In single-workspace mode, links in emails take their origin from a public-URL setting (e.g. `CRM_PUBLIC_URL`), required in that mode; and emails written to stdout without SMTP go to plain stdout, never through the structured logs or OTLP, since they carry invite and reset tokens (both agreed: "ok on all")
  - [ ] Other:

- [x] **A3. What form does CRM_SESSION_KEY take?** — built (task foundation/01 · server/internal/config/config.go (parseSessionKey))
  The brief names the variable but not its format or length.
  - [x] At least 32 random bytes, base64-encoded (standard or URL alphabet, padded or not), e.g. `openssl rand -base64 32` _(recommended, built)_
  - [ ] Hex-encoded 32 bytes
  - [ ] Any string of 32 or more characters
  - [ ] Other:

- [x] **A4. Do requests get trace ids when no OTLP endpoint is configured?** — built (task foundation/01 · server/internal/telemetry/telemetry.go (Setup))
  The brief says "no-op otherwise", but CLAUDE.md requires the trace id in every log line and error response, which a no-op tracer cannot provide.
  - [x] Yes: the SDK tracer provider runs without an exporter, so logs, the Traceparent header and error bodies always carry a trace id; nothing is exported _(recommended, built)_
  - [ ] No: a fully no-op provider, so there are no trace ids without a collector
  - [ ] Other:

- [x] **A5. How long is the graceful shutdown grace?** — built (task foundation/01 · server/internal/app/app.go (DefaultShutdownTimeout))
  The brief asks for a graceful shutdown on SIGTERM without a duration.
  - [x] 8 s fixed (DefaultShutdownTimeout), under Docker's default 10 s before SIGKILL _(recommended, built)_
  - [ ] Configurable through an environment variable
  - [ ] 30 s
  - [ ] Other:

- [x] **A6. Should the server write an access log line per request?** — built (task foundation/01 · server/internal/app/app.go)
  CLAUDE.md asks for quiet logs and no personal data in them; the brief doesn't mention access logs.
  - [x] No: traces and otelhttp metrics cover requests, keeping logs quiet and free of client IPs and paths _(recommended, built)_
  - [ ] Yes, at info level, excluding /healthz and /readyz
  - [ ] Yes, at debug level
  - [ ] Other:

- [x] **A7. At what level is a failing readiness check logged?** — built (task foundation/01 · server/internal/app/app.go (readyz))
  No readiness checks exist yet (task 02 adds the database). Logging at error level on every probe would flood the logs and break the quiet-logs rule.
  - [ ] Warn: not-ready is a state the orchestrator acts on and probes repeat it every few seconds _(recommended, built)_
  - [ ] Error, once per probe
  - [x] Other: warn once when readiness changes to not-ready (naming the dependency) and info once when it is ready again; nothing on repeated probes (Wille asked for a recommendation, 2026-12-14; logs only for exceptional events: "logs should be quiet, only for exceptional events. Tracing is for request level stuff.")

- [ ] **A8. How does crmd get the migration owner's credentials, given that the app connects as crm_app?** — built (task foundation/02 · server/internal/config/config.go (EnvDatabaseOwner, LoadDatabaseOwnerURL); docs/SPEC.md §4.6 configuration table)
  The brief requires two roles and migrations on `crmd serve` start, but names only CRM_DATABASE_URL. SET ROLE would let any SQL running in the app RESET ROLE back to the table owner.
  - [x] A second required variable, CRM_DATABASE_OWNER_URL, used only to migrate; CRM_DATABASE_URL is the crm_app connection _(recommended, built)_
  - [ ] One owner URL, with crmd switching to crm_app by SET ROLE on each connection
  - [ ] One owner URL plus a crm_app password variable; crmd builds the app URL itself
  - [ ] Other:

- [ ] **A9. Who creates the crm_app role?** — built (task foundation/02 · server/migrations/00001_workspaces.sql (the DO block); docs/SPEC.md §4.4 Roles)
  Roles belong to the whole cluster and carry a password. Task 07's Compose setup must then create crm_app, e.g. in a Postgres init script.
  - [x] The deployment creates it (LOGIN, NOSUPERUSER, NOBYPASSRLS, with a password) before the first migration; migration 1 only checks it and fails if it is missing or exempt from RLS _(recommended, built)_
  - [ ] Migration 1 creates it if missing (the owner then needs CREATEROLE)
  - [ ] crmd creates it, or sets its password, from CRM_DATABASE_URL at every start
  - [ ] Other:

- [ ] **A10. Which values may workspaces.default_locale take?** — built (task foundation/02 · server/migrations/00001_workspaces.sql; docs/SPEC.md §4.4 Workspaces)
  The brief names the column but not its domain. Adding a locale later then needs a migration.
  - [x] One of the 12 locales of §5.2, enforced by a CHECK constraint, default en-US _(recommended, built)_
  - [ ] Any non-empty text, validated in Go
  - [ ] Other:

- [ ] **A11. May the app role delete workspaces?** — built (task foundation/02 · server/migrations/00001_workspaces.sql (GRANT); docs/SPEC.md §4.4 Workspaces)
  No workspace deletion is specified. It can be granted in a later migration when deletion (and what happens to the workspace's data) is designed.
  - [x] No: crm_app gets SELECT, INSERT and UPDATE on workspaces only _(recommended, built)_
  - [ ] Yes: grant DELETE too
  - [ ] Other:

## Settled
