---
title: PQL evaluations read only the signals their conditions need
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.10.9]             # the docs/SPEC.md section(s)
tests: [server/internal/pql/reads_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/08
---

## Trigger

The review loop (server-store#1, server-inbound#1, server-inbound#2) found that `ListPqlSignals` read
every signal of the rules' types a person ever had. It did so on every `ingest.record` and, in a rule
change, for every new and qualified lead, while the per-product lock that ingest waits on was held. The
cost of an event therefore grew with the person's whole history.

## Decision

`pql.Evaluate` stays pure and is still the one definition of what a condition means. `ListPqlSignals`
returns only the signals an evaluation can use:
- an `event` condition gets the newest signal of its type (one row);
- a `count_at_least` condition gets the newest `count` signals of its type from `withinDays` × 24
  hours before now on. Signals dated ahead of now are included, and the rows are read newest first,
  so a signal on the window's edge never takes the place of one inside it;
- a `property_at_least` condition gets the signal of its type with the highest numeric value
  (Postgres `numeric`, exact) of its property, carrying only that property.

A signal asked for twice comes back once, with the properties asked of it merged. Evaluate gives the
same result over these rows as over all of the person's signals. A property test against Postgres
(`TestSignalsReadAreEnough`) pins this, with a test of the window's edge and one of the row count.

## Alternatives turned down

- Pushing each condition into SQL (EXISTS, a windowed count, a numeric comparison) and evaluating
  aggregates per condition. Turned down because it would define the conditions a second time, in SQL,
  next to `pql.Evaluate`, which R-3.10.9 asks to be pure and property-tested. Reducing the rows keeps a
  single definition and bounds the rows just as well.
- Leaving the read unbounded. Turned down because the cost grows with a person's history, inside the
  lock ingest shares.

## Conventions taken during the build

- The windows are hours (`withinDays * 24`), not calendar days, so the session's time zone and DST do
  not move them. Evaluate's 24-hour periods are counted the same way.
