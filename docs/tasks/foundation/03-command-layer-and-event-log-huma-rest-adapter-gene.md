---
title: 'Command layer and event log, huma REST adapter, generated OpenAPI, breaking-change check'
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/, api/, Makefile] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/02]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [3.12, 4.1, 4.2, 5.3]  # the docs/SPEC.md section(s)
acceptance: [server/internal/command/command_test.go, server/internal/command/idempotency_test.go, server/internal/httpapi/openapi_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T15:31:44.626Z'
base: e33653f30fc73c6f2b2a9048d62e5157fd16118b
built: '2026-12-14T15:54:16.499Z'
built-tree: d3acf55c5d5540167dcce7a5506001e3abfb3a42
units: [api-contract, dependencies, infra, server-core, server-tenancy-auth]
blocked-by:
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

Conventions taken without asking (technical, recorded in docs/decisions/2026-12-14-command-layer-*,
-huma-used-below-*, -oasdiff-pinned-*):

- **REST shape (convention of the brief):** every command is `POST /v1/commands/<name>`, input as the
  JSON body, output as the 200 body; headers `Idempotency-Key`, `If-Match` (expected version) and, on a
  replay, `Idempotent-Replayed: true`. Queries will be resource-style `GET` routes under `/v1` (none
  yet). Recorded in spec §5.3.
- `command.Define[In, Out](Info, Handler)`; the `Handler` takes `actor *command.Actor` (not `Actor` by
  value as the brief wrote: the strict lint refuses passing the 104-byte struct by value); the layer
  deep-copies the actor per run and hands checks and handlers copies of their own.
- Authorisation chain `[]command.Check` (`RolePermission`, `BusinessLineAccess`); inputs name lines by
  implementing `LineScoped`; optional `Validator` and `EventArguments` on inputs.
- Errors: `*command.Error{Kind, Code, Detail}` → problem+json statuses and codes as in spec §5.3; only
  500 is logged (once, "command failed").
- Idempotency handled in the command's own transaction (lookup, then `INSERT ... ON CONFLICT DO
  NOTHING`; a run that loses the race rolls back and replays the winner's result).
- Migration 2: `events` (INSERT, SELECT for `crm_app`) and `idempotency_keys` (INSERT, SELECT, DELETE),
  both standard tenant tables with isolation fixtures; sqlc maps nullable `uuid` to `*uuid.UUID`.
- Handlers cannot write events: `InsertEvent` is called only from `command/layer.go`, enforced by a
  test that parses the server's Go files.
- huma v2.41.0 below its generic `Register`: operations built from the registry by reflection,
  validated in the adapter, OpenAPI 3.1; `server/cmd/openapi` writes `api/openapi.yaml` (`make gen`);
  `make lint-server` fails when it is stale.
- oasdiff v1.44.0 as a `go tool` in `server/tools/go.mod`; `make lint-api` runs `oasdiff breaking
  --fail-on ERR` against `main`'s (or `origin/main`'s) `api/openapi.yaml`, skipped while main has none.
- `app.Commands()` is the server's registry (empty: no placeholder commands ship); `crmd serve` mounts
  it with `httpapi.Unauthenticated` until sign-in exists (task foundation/05).
- Request bodies are limited to 1 MiB; schema validation (422) comes before authorisation (403),
  after authentication (401).

Assumptions (reported to the workflow for docs/assumptions/foundation.md; the spec marks them #a12–#a16
in the order reported):

- A12: idempotency keys are scoped to the actor; the same key with another command or input is 409.
- A13: crmd itself (actor kind `system`) holds every permission and every business line.
- A14: the expected version travels as `If-Match: "<version>"`.
- A15: a failed command stores nothing under its key, so a retry runs again.
- A16: invalid input is 422 `invalid_input` with every reason; malformed requests are 400.
