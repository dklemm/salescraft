---
title: 'Append-only rows of a dated run take the layer''s time at insert'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm, architecture]    # one or two of the spec's areas, e.g. invoicing
spec: ["3.12", "4.6"]        # the docs/SPEC.md section(s)
tests: [server/internal/deal/deal_test.go, server/internal/demo/demo_test.go, server/internal/command/clock_test.go, server/internal/command/command_test.go, server/internal/store/events_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/14            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/14, the follow-up named in
docs/decisions/2026-12-15-demo-data-dated-runs-move-the-transaction-s-timestamps-after.md: `crmd admin
seed-demo` dated records and events, but `deal_stage_changes.changed_at` is append-only (the app role
may only insert it), so the layer could not move it after the handler and every seeded deal "moved"
on the day it was seeded. Reports (stage durations, conversion, sales cycle) read that history. The
dated event was written by a hand-written statement in `layer.go`, next to the generated
`InsertEvent`.

## Decision

- `command.Tx.DatedAt() *time.Time` is the run's time in a dated run (actor `system` on a layer built
  `WithDatedClock`) and nil in every other run. A query that writes an append-only row takes it as
  `coalesce(sqlc.narg(x)::timestamptz, now())`.
- `InsertStageChanges` takes `changed_at` that way; the deal package's one writer of stage changes
  (`stageChange`, used by deal.create, deal.move and stage.delete's mover `deal.MoveStageDeals`) passes
  `tx.DatedAt()`.
- `InsertEvent` takes `occurred_at` that way; the layer passes `tx.DatedAt()`. The layer's own SQL
  statement for dated events is gone, and `TestOnlyTheLayerWritesEvents` now refuses any SQL of its own
  writing to `events`, the layer's included.
- Who may move the clock is unchanged: only the layer's construction option, which no adapter exposes.

## Alternatives turned down

- **Pass `Tx.Now()` (never nil) to the inserts:** outside a dated run it is Go's wall clock, a little
  after the transaction's start, so a normal deal.move would record `changed_at` after the deal's own
  `stage_entered_at` (set by `now()`) and the event's `occurred_at` would drift from the run's other
  timestamps. Keeping `now()` outside dated runs keeps one time per transaction.
- **Pass `Tx.Now()` to every query and drop `now()` from them (stage_entered_at, won_at, ...):** the
  cleanest form, but a rewrite of the queries and handlers of every part; the layer's after-the-handler
  move already dates updatable columns. Left for when a part is reworked.
- **Let the app role update `deal_stage_changes.changed_at` so the layer's move reaches it:** would
  make the stage history editable by the app role, weakening the append-only guarantee for every run.

## Conventions taken during the build

- The nil-means-now() form is a `*time.Time` (sqlc's nullable timestamptz override), so no sentinel
  time exists.
