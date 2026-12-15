---
title: 'Demo stage history backdated: deal handlers write stage changes and events at the command layer''s clock'
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/deal/, server/internal/store/, server/internal/command/, server/internal/demo/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/08]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/demo/demo_test.go, server/internal/deal/deal_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T09:21:47.972Z'
base: df5c77c651ba03537157bb82276790fa0c028bf0
built: '2026-12-15T09:29:14.231Z'
built-tree: 0b90d5ad33c1ce8f61afda8441acf0f1ab7fc816
units: [server-core, server-crm, server-store]
blocked-by:
---

## Brief

Follow-up to crm-core/08 (its builder could not reach the deal package). `crmd admin seed-demo` runs real
commands with the command layer's clock set back in time, but deal_stage_changes.changed_at and the
events' occurred_at still take the database's now(), so seeded deals all "moved" today. Reports (stage
durations, conversion, sales cycle) read these. Make the deal handlers pass the transaction's clock
(Tx.Now()) to the stage-change insert, and the event insert take occurred_at from the layer instead of
the statement's now(), so only the operator's clock (actor system) can move them (as crm-core/08 built).
Tests: a seeded workspace has stage changes spread over the seeded period, in order per deal; a normal
command still records the real time; agents and people cannot set the clock.

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `Tx.DatedAt()` (nil outside dated runs) rather than `Tx.Now()` is passed to the inserts, which fall
  back to `now()`: a normal run keeps one time per transaction (the stage change equals the deal's
  `stage_entered_at`, the event the run's other timestamps). Technical, recorded in
  docs/decisions/2026-12-15-append-only-rows-of-a-dated-run-take-the-layer-s-time-at-ins.md.
- The layer's hand-written dated-event statement is gone; `TestOnlyTheLayerWritesEvents` now refuses
  any SQL of the layer's own writing to `events`.
- No assumptions: the behaviour (seeded history dated, real time otherwise, only crmd's operator can
  set the clock) is the spec's (§3.12, §4.6) and the brief's.
