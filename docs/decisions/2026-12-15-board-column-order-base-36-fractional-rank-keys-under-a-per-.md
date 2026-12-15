---
title: 'Board column order: base-36 fractional rank keys under a per-column advisory lock'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm/deals]            # one or two of the spec's areas, e.g. invoicing
spec: [R-3.6.4]                     # the docs/SPEC.md section(s)
tests: [server/internal/deal/rank_property_test.go, server/internal/deal/deal_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/05            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/05: deals are ordered by hand in a board column, new ones at the top (docs/assumptions/crm-core.md#a6), and concurrent moves must not collide.

## Decision

A deal's place in its column is a `rank` text key in base 36 (`0-9a-z`, no trailing `0`, at most 32 characters) compared bytewise (`COLLATE "C"`). A move takes the key between its new neighbours (fractional indexing, after Greenspan's "Implementing fractional indexing"); when none fits in 32 characters, the column's deals are respaced evenly (`Spread`) in one statement. Every command that places a deal first takes `pg_advisory_xact_lock` on the column (workspace, stage), so two moves into one column are serialised and never read the same neighbours.

## Alternatives turned down

- Integer positions renumbered on every move: writes every deal below the drop point; a busy column rewrites many rows per drag.
- Floating-point midpoints: run out of precision after ~50 inserts at one spot and need the same rebalance anyway, with float comparison pitfalls in SQL.
- A row lock on the stage instead of an advisory lock: would conflict with stage.update and bump nothing useful; the advisory lock locks only the column order.
- A fractional-indexing library: the algorithm is ~60 lines and the dependency would add supply-chain surface for it.
