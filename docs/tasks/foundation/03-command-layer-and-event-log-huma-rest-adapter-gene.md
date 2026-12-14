---
title: 'Command layer and event log, huma REST adapter, generated OpenAPI, breaking-change check'
proposal: docs/proposals/foundation.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/, api/, Makefile] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/02]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: ["3.12", "4.1", "4.2", "5.3"]  # the docs/SPEC.md section(s)
acceptance: [server/internal/command/command_test.go, server/internal/command/idempotency_test.go, server/internal/httpapi/openapi_test.go]  # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 3 of the foundation proposal: the command layer and event log (spec §3.12, D5, E11, E12).

- `server/internal/command`: a `Command` definition = name (e.g. `workspace.rename`), input type (huma
  schema tags), output type, required permission, handler `func(ctx, tx Tx, actor Actor, in In) (Out,
  []EntityRef, error)`. A registry holds every command.
- `Actor`: kind (`user` | `agent` | `system`), id, workspace, role, business-line access (all or a set),
  and for approved agent proposals the approver (field present now, used later).
- `command.Run(ctx, actor, name, input, opts)` with opts carrying an idempotency key and an expected
  version: authorise (a pluggable chain of checks; now: role permission and business-line access when the
  input names a line; later agent policy and outreach rules are added as further checks) → idempotency
  (same actor + key + command returns the stored result; same key with different input is a 409 error) →
  handler inside `store.WithTenant` → insert exactly one `events` row in the same transaction → commit.
  Handlers cannot write events.
- Migration: `events` (append-only; `crm_app` has INSERT and SELECT only) and `idempotency_keys` (expire
  after 24 h; expired rows deleted lazily on insert *(convention)*).
- Optimistic concurrency helper: updates with `WHERE version = $expected`; a miss becomes a typed
  `ErrConflict` → HTTP 409.
- Errors: typed domain errors with stable codes → problem+json (`type`, `title`, `status`, `code`,
  `detail`, `traceId`) in `server/internal/httpapi`. Expected outcomes (validation, not found, forbidden,
  conflict) are never logged at error level.
- `server/internal/httpapi`: huma on chi; every registered command is exposed under `/v1` automatically
  from the registry *(convention: `POST /v1/commands/<name>` for commands, plus resource-style GET routes
  for queries; record the chosen shape in the task's Built section and spec §5.3)*.
- `make gen` exports `api/openapi.yaml` from the registry; `lint-server` fails when it is stale; the gate
  runs `oasdiff breaking` against `main`'s `api/openapi.yaml` (skipped while main has none).
- Tests define test-only commands; no placeholder commands ship.

Read first: CLAUDE.md (rules), docs/SPEC.md §4 (architecture), docs/proposals/foundation.md (§3 design,
§5 tests), .agents/review-context.md ("architecture", "tests"). Tool versions from mise.toml. Docker is the
host's rootless daemon (see .agents/ENVIRONMENT.md): if test containers' ports are unreachable from the
sandbox, record it in ENVIRONMENT.md "Gotchas" and add a `make test-server-docker` runner as described
in /discipline:stack's go-react-postgres example. Check every new dependency (maintained, licence not
AGPL/SSPL/BUSL) and pin it. Keep `make check` green; never weaken lint.

## Tests

- `command_test.go`: one event per successful command, none on failure (rollback); authorisation denials
  write no event and return 403; line-restricted actors are denied commands naming another line;
  property test (rapid): for random sequences of commands, the event count equals successful commands.
- `idempotency_test.go`: replay returns the same result without a second event; same key with different
  input → 409; property test over random retries.
- `openapi_test.go`: every registered command appears in the generated spec; the committed
  `api/openapi.yaml` equals the generated one.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
