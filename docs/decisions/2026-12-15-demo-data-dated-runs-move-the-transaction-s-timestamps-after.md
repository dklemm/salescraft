---
title: 'Demo data: dated runs move the transaction''s timestamps after the handler'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm, architecture]    # one or two of the spec's areas, e.g. invoicing
spec: ["3.12", "4.6"]        # the docs/SPEC.md section(s)
tests: [server/internal/command/clock_test.go, server/internal/demo/demo_test.go, server/cmd/crmd/admin_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/08            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/08 builds `crmd admin seed-demo`: ordinary commands run as actor `system` "with the
layer's clock set back in time per command, so records, events and the audit trail are real and dated
over the last 120 days" (docs/proposals/crm-core.md §3.7). The handlers of steps 2–7 set every
timestamp with the database's `now()` (column defaults and `UPDATE ... SET x = now()` in the sqlc
queries), which is the transaction's start and cannot be set; the task owns only the command layer,
the demo package and crmd, not the handlers, the queries or the migrations.

## Decision

- `command.WithDatedClock` sets the layer's clock and makes every run of actor `system` on it a
  *dated run*, at the clock's time truncated to microseconds; runs of people and agents never are,
  and crmd's own runs on any other layer are not either. `command.WithClock` sets only the clock
  idempotency keys expire by (auth's production layer and tests use it) and dates nothing; only
  `internal/demo` builds a layer with `WithDatedClock` (a review finding split the two, so the rule
  is enforced by the option rather than by convention).
- After the handler of a dated run, in its transaction, the layer moves every `timestamptz` value that
  equals `now()` in the rows the transaction wrote (`xmin = pg_current_xact_id()::xid`) to the run's
  time, in every tenant table (row-level security forced, a `workspace_id` column) whose column the app
  role may update. The columns are read from the catalogue (`pg_attribute`, `has_column_privilege`)
  once per layer, in the first dated run; the moves go in one batch.
- The output's copies of those timestamps are moved too, through its JSON form (strings that are an
  RFC 3339 time equal to the transaction's start), decoded back into the output type, as an
  idempotency replay already does. Numbers keep their written form (`UseNumber`).
- The event of a dated run is inserted with `occurred_at` by a statement of the layer's own in
  `layer.go`, since the generated `InsertEvent` leaves the time to the database and `events` is
  append-only. `TestOnlyTheLayerWritesEvents` allows that one statement in `layer.go` and still fails
  on any other SQL writing to `events`.
- `Tx.Now()` gives handlers the run's time (the wall clock outside dated runs), for times they compute
  in Go.
- `server/internal/demo`: `New(seed, now)` is a pure, deterministic plan (math/rand/v2 PCG seeded by
  the seed) of typed steps that name records by index; `Seed` refuses a workspace with CRM data, then
  runs each step through a layer of its own with the clock set to the step's time, resolving indexes to
  the ids the commands answered. The plan's invariants are property-tested (rapid); the run is tested
  against Postgres.

## Alternatives turned down

- **Handlers take `Tx.Now()` and pass it to every query (`@now` instead of `now()`):** the cleanest
  form, but it rewrites the queries, handlers and column defaults of steps 2–7, outside this task's
  paths. `Tx.Now()` exists so new code can do so; moving the existing handlers is a follow-up.
- **Shadowing `now()` with a function earlier on the `search_path`:** column defaults are bound to
  `pg_catalog.now` when the table is created, so only query text would follow; it also needs a
  migration and an object the app role may create.
- **Backdating with SQL after the seed (fixtures or updates outside the commands):** bypasses the
  command layer (CLAUDE.md "Every change is a command") and the events; the proposal turned down SQL
  fixtures (§4).
- **A per-run option (`Options.At`) instead of the layer's clock:** any adapter could pass it through;
  the clock is a construction-time option no adapter exposes, which is how "only crmd's operator may
  set the clock" is kept.
- **Matching the moved rows by timestamp alone, without `xmin`:** a concurrent transaction starting in
  the same microsecond could have its rows moved; `xmin` limits the move to the run's own rows.

## Tried and abandoned

- Inserting the dated event from `clock.go`: the guard test flags SQL writing to `events` anywhere
  outside the layer's own file; the statement lives in `layer.go`.

## Conventions taken during the build

- Append-only tables keep the real time: `deal_stage_changes.changed_at` (insert-only for the app role)
  is not backdated, so a seeded deal's stage history shows the seeding time, while its
  `stage_entered_at`, `touched_at`, `won_at` and `lost_at` are dated. Fixing it needs the deal handlers
  to pass `Tx.Now()` (the follow-up above). Done in crm-core/14: stage changes and the event now take
  the run's time at insert, and the layer's own event statement is gone
  (docs/decisions/2026-12-15-append-only-rows-of-a-dated-run-take-the-layer-s-time-at-ins.md).
- The plan's step times start on day −119 (08:00 UTC): a day 120 days back may have begun more than
  120 days before the run.
