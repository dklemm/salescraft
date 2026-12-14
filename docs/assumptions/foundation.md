# Assumptions: Foundation (server, web, tenancy, auth, command layer)

Proposal: [docs/proposals/foundation.md](../proposals/foundation.md) · its tasks: `discipline tasks list --proposal foundation`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. Which configuration variables are required at start?** — built (task foundation/01 · server/internal/config/config.go (Load); docs/SPEC.md §4.6 configuration table)
  The brief lists the variables but not which are required. Nothing uses the database, SMTP or session key yet, but the deployment always sets them, and Q2 settled that SMTP is part of v0.1.
  - [x] CRM_DATABASE_URL, CRM_BASE_DOMAIN, CRM_SMTP_URL and CRM_SESSION_KEY are required now; CRM_HTTP_ADDR defaults to :8080; CRM_SINGLE_WORKSPACE and OTEL_EXPORTER_OTLP_ENDPOINT are optional _(recommended, built)_
  - [ ] Require only what the code uses today (nothing beyond the defaults) and make each required in the task that starts using it
  - [ ] Make SMTP optional, with invites and resets disabled when it is unset
  - [ ] Other:

- [ ] **A2. Is CRM_BASE_DOMAIN required in single-workspace (self-hosting) mode too?** — built (task foundation/01 · server/internal/config/config.go)
  Q3 settled subdomain routing when hosted and a single-workspace mode by config, but not whether a base domain is still needed in that mode.
  - [x] Yes: it is always required (links in emails and cookies need it), and CRM_SINGLE_WORKSPACE only switches how the workspace is resolved _(recommended, built)_
  - [ ] No: exactly one of CRM_BASE_DOMAIN or CRM_SINGLE_WORKSPACE
  - [ ] Other:

- [ ] **A3. What form does CRM_SESSION_KEY take?** — built (task foundation/01 · server/internal/config/config.go (parseSessionKey))
  The brief names the variable but not its format or length.
  - [x] At least 32 random bytes, base64-encoded (standard or URL alphabet, padded or not), e.g. `openssl rand -base64 32` _(recommended, built)_
  - [ ] Hex-encoded 32 bytes
  - [ ] Any string of 32 or more characters
  - [ ] Other:

- [ ] **A4. Do requests get trace ids when no OTLP endpoint is configured?** — built (task foundation/01 · server/internal/telemetry/telemetry.go (Setup))
  The brief says "no-op otherwise", but CLAUDE.md requires the trace id in every log line and error response, which a no-op tracer cannot provide.
  - [x] Yes: the SDK tracer provider runs without an exporter, so logs, the Traceparent header and error bodies always carry a trace id; nothing is exported _(recommended, built)_
  - [ ] No: a fully no-op provider, so there are no trace ids without a collector
  - [ ] Other:

- [ ] **A5. How long is the graceful shutdown grace?** — built (task foundation/01 · server/internal/app/app.go (DefaultShutdownTimeout))
  The brief asks for a graceful shutdown on SIGTERM without a duration.
  - [x] 8 s fixed (DefaultShutdownTimeout), under Docker's default 10 s before SIGKILL _(recommended, built)_
  - [ ] Configurable through an environment variable
  - [ ] 30 s
  - [ ] Other:

- [ ] **A6. Should the server write an access log line per request?** — built (task foundation/01 · server/internal/app/app.go)
  CLAUDE.md asks for quiet logs and no personal data in them; the brief doesn't mention access logs.
  - [x] No: traces and otelhttp metrics cover requests, keeping logs quiet and free of client IPs and paths _(recommended, built)_
  - [ ] Yes, at info level, excluding /healthz and /readyz
  - [ ] Yes, at debug level
  - [ ] Other:

- [ ] **A7. At what level is a failing readiness check logged?** — built (task foundation/01 · server/internal/app/app.go (readyz))
  No readiness checks exist yet (task 02 adds the database). Logging at error level on every probe would flood the logs and break the quiet-logs rule.
  - [x] Warn: not-ready is a state the orchestrator acts on and probes repeat it every few seconds _(recommended, built)_
  - [ ] Error, once per probe
  - [ ] Other:

## Settled
