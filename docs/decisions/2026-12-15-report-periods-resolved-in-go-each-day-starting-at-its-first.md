---
title: Report periods resolved in Go, each day starting at its first instant in the zone
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.16.5]                     # the docs/SPEC.md section(s)
tests: [server/internal/report/period/period_test.go, server/internal/report/params_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: reports/01             # where it came from: docs/proposals/reports.md, task reports/01
---

## Trigger

Task reports/01 (docs/proposals/reports.md §3.1, §4): periods are calendar dates in the reader's IANA
zone, cut into ISO weeks, months and quarters, and must agree to the instant between the buckets and
the SQL that counts deals in them, across changes of offset.

## Decision

Package `server/internal/report/period` (pure Go, `time/tzdata` embedded) resolves periods, buckets
and today; SQL receives instants and dates only and never interprets a zone. A date's first instant is
found by a binary search over the seconds within 48 hours of its UTC midnight for the first instant
whose date in the zone is that date or later. That is the zone's midnight, or the change of offset
where one skipped midnight (America/Santiago, America/Havana), or the next day's start for a date the
zone skipped entirely (Pacific/Apia, 30 December 2011). A period is the instants from `from`'s first
instant to the first instant of the day after `to`; buckets are cut the same way.

## Alternatives turned down

- `AT TIME ZONE` in Postgres: a second zone database, which can be of another version than Go's.
- `time.Date(y, m, d, 0, 0, 0, 0, loc)` as the start of a day: where midnight does not exist Go
  documents that the result is not guaranteed, and it can land in the day before.
- Stepping from a candidate with `ZoneBounds`: correct but several cases (a skipped midnight, a
  repeated one, a skipped day) to get right one by one; the search covers them with one rule.
