---
title: 'Command layer: registry of typed commands, pointer actor copied per run, idempotency and the event in the command''s transaction'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["3.12", "4.1"]        # the docs/SPEC.md section(s)
tests: [server/internal/command/command_test.go, server/internal/command/idempotency_test.go, server/internal/command/registry_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/03          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/03 (step 3 of the foundation proposal): the command layer of spec §3.12 (D5, E11, E12):
a command definition, an actor, `Run` that authorises, honours idempotency keys, runs the handler in
one tenant transaction and writes exactly one event.

## Decision

- **`command.Define[In, Out](Info, Handler)`** returns a typed `*Def`; `Info` is name
  (`<area>.<verb>`, lower snake case, checked), permission (one of the rows of spec §2, checked),
  summary, description. Mistakes panic when the registry is built. A `Registry` holds every command;
  `app.Commands()` is the server's registry, which adapters and `make gen` read.
- **`Handler` is `func(ctx, tx command.Tx, actor *command.Actor, in In) (Out, []EntityRef, error)`.**
  The brief wrote `actor Actor`; the actor is 104 bytes and the strict lint (`gocritic hugeParam`)
  refuses passing it by value, so every function takes `*Actor`. The layer copies the caller's actor
  once (`clone`, deep: line set and approver) and hands checks and handlers copies of their own, so
  nothing they do changes the actor the event records.
- **`Tx`** carries the sqlc queries and the `pgx.Tx`, and the expected version (`Tx.ExpectedVersion()`);
  `command.CheckVersion(rows, err)` turns an update guarded by `WHERE version = $expected` that matched
  nothing into `ErrConflict`.
- **Authorisation is a chain of `Check`s** (`DefaultChecks`: `RolePermission` then `BusinessLineAccess`;
  `WithChecks` replaces it), run before the transaction; the first refusal wins. An input names
  business lines by implementing `LineScoped`. The agent policy and outreach rules join as checks.
  Optional `Validator` (input rules beyond the schema) and `EventArguments` (what the event keeps of an
  input holding secrets) are interfaces on the input.
- **Errors:** `*command.Error{Kind, Code, Detail}`; `errors.Is` matches kind and code. Kinds are the
  expected outcomes (invalid, unauthenticated, forbidden, not found, conflict); anything else is a
  failure of the server.
- **Idempotency in the command's own transaction:** look up the unexpired key (same command and input
  hash → replay; otherwise `ErrIdempotencyKeyReused`), else run, write the event, delete the workspace's
  expired keys and `INSERT ... ON CONFLICT DO NOTHING` the key with the result. A concurrent run with
  the same key blocks on that insert; the loser inserts nothing, rolls back and runs once more, which
  then replays the winner's result. Failed commands store nothing.
- **Events through one sqlc query (`InsertEvent`), called only from `layer.go`:** a test parses every
  non-generated Go file under `server/internal` and fails on any other caller, or on SQL that inserts
  into `events`. The database grants the app role only INSERT and SELECT on `events`.
- Each run is a span `command <name>`; expected outcomes add `command.error_code`, other errors mark
  the span as an error.

## Alternatives turned down

- **Actor by value, with `//nolint:gocritic` on every handler:** a suppression in every feature package
  forever; the pointer with a per-run copy gives the same safety.
- **Shrinking `Actor` below the lint threshold (kind and role as small integers):** loses readable
  values in logs and JSON, and breaks again with the next field.
- **A separate database role or a trigger for writing events:** stronger, but one more connection pool
  or session setting per command; the architecture test plus the grants cover it for now.
- **Idempotency keys checked in a transaction of their own before the command:** two transactions,
  and a window where two concurrent retries both run.
- **Storing failed results under the key (Stripe-style):** a retry after a transient failure would be
  answered with the failure for 24 hours. (Assumption, listed for the product owner.)
