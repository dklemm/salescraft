---
title: 'Server skeleton: crmd, config, logs and tracing, healthz, lint and tests in the gate'
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/, Makefile, .github/, mise.toml, mise.lock] # the paths this task changes; nobody else edits them meanwhile
depends-on: []               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [4.1, 4.2, 4.3, 4.6]   # the docs/SPEC.md section(s)
acceptance: [server/internal/config/config_test.go, server/internal/app/app_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T13:01:21.915Z'
base: bda64d6afae4bde55b564eb50c3d5a21b37ad09a
built: '2026-12-14T13:14:48.603Z'
built-tree: 6970d0cf9baae0da2f019a5bb1ad7c56a6b587bd
units: [dependencies, infra, server-core]
blocked-by:
---

## Brief

Step 1 of the foundation proposal. Create the Go module `server/` (module path `github.com/chaordic-io/crm/server`
*(convention; change if Wille names another)*), Go version from mise.toml.

- `server/cmd/crmd/main.go`: subcommands `serve` (default) and `admin` (placeholder group for later tasks).
- `server/internal/config`: config from environment variables only (`CRM_HTTP_ADDR` default `:8080`,
  `CRM_DATABASE_URL`, `CRM_BASE_DOMAIN`, `CRM_SINGLE_WORKSPACE`, `CRM_SMTP_URL`, `CRM_SESSION_KEY`,
  `OTEL_EXPORTER_OTLP_ENDPOINT`), validated at start with clear errors; secrets never logged.
- `server/internal/app`: composes the server; HTTP via chi; `GET /healthz` (liveness, 200 `ok`) and
  `GET /readyz` (200 when dependencies are ready; for now always ready); graceful shutdown on SIGTERM.
- Observability: `log/slog` JSON handler with trace and span ids on every line (OTel bridge); OpenTelemetry
  SDK with OTLP exporter when `OTEL_EXPORTER_OTLP_ENDPOINT` is set, no-op otherwise; chi middleware for
  traces; trace id in a response header (`Traceparent`) and in error bodies.
- `server/internal/testutil`: a test `slog.Handler` that captures logs, and a helper that fails a test on
  any error-level log it did not expect (CLAUDE.md "Observable, with quiet logs").
- `.golangci.yml` in `server/` with a strict set (at least: errcheck, govet, staticcheck, gosec, revive,
  errorlint, wrapcheck, contextcheck, bodyclose, noctx, sqlclosecheck, unparam, gocritic, misspell,
  gofumpt, goimports), zero issues.
- Makefile: `lint-server` (golangci-lint, pinned version via `go run` or mise), `test-server`
  (`go test -race -count=1 -coverprofile=... ./...`), a coverage gate script `scripts/coverage-gate.sh`
  (≥ 80 % per package with code; a package with code and no tests fails) — note `scripts/` is owned by
  task 07 later, so put the script under `server/scripts/` here; `vuln-server` (govulncheck); `lint`,
  `test` aggregate targets; `check` = lint test vuln discipline-check.
- `.github/workflows/check.yml`: keep it working (mise installs Go).
- `mise.toml`: add golangci-lint and govulncheck if installed through mise *(convention)*.

Read first: CLAUDE.md (rules), docs/SPEC.md §4 (architecture), docs/proposals/foundation.md (§3 design,
§5 tests), .agents/review-context.md ("architecture", "tests"). Tool versions from mise.toml. Docker is the
host's rootless daemon (see .agents/ENVIRONMENT.md): if test containers' ports are unreachable from the
sandbox, record it in ENVIRONMENT.md "Gotchas" and add a `make test-server-docker` runner as described
in /discipline:stack's go-react-postgres example. Check every new dependency (maintained, licence not
AGPL/SSPL/BUSL) and pin it. Keep `make check` green; never weaken lint.

## Tests

- `config_test.go`: valid env loads; each missing/invalid required value gives its error; secrets are
  redacted in the config's `String()`/log form (property test with rapid over random secret strings).
- `app_test.go`: `/healthz` and `/readyz` return 200; a request carries a trace id in the response header;
  no error logs during a normal request (log-capture helper); graceful shutdown completes.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Module path `github.com/chaordic-io/crm/server` (the brief's convention); Go 1.27.5 from mise.toml.
- Packages: `cmd/crmd`, `internal/config`, `internal/app`, `internal/telemetry` (providers and the log
  handler), `internal/httpapi` (the problem+json writer, for now), `internal/testutil` (log capture and
  a test configuration). `server/scripts/coverage-gate.sh` with a Go test beside it.
- Decisions recorded: observability wiring
  (docs/decisions/2026-12-14-server-observability-explicit-otel-providers-slog-json-plus-.md), stdlib
  subcommands (docs/decisions/2026-12-14-crmd-subcommands-with-the-standard-library-no-cli-framework.md),
  tools in mise and the lint set (docs/decisions/2026-12-14-go-lint-and-vulnerability-tools-pinned-in-mise-golangci-lint.md).
- `golang.org/x/net` raised to v0.64.0 (indirect) for GO-2026-7051, which govulncheck found reachable
  through the OTLP metric exporter.
- Assumptions (reported to the build loop for docs/assumptions/foundation.md): which variables are
  required (database, base domain, SMTP, session key) and that `CRM_BASE_DOMAIN` is required even with
  `CRM_SINGLE_WORKSPACE`; the session key's form (≥ 32 bytes, base64); trace ids generated with no
  collector configured; an 8 s shutdown grace; no per-request access log (traces and metrics cover
  requests); `/readyz` failures logged at warn, not error.
- No test containers in this task, so the Docker reachability question in .agents/ENVIRONMENT.md stays
  open for task foundation/02.
