---
title: 'Deal flags and due states computed in Go in the reader''s time zone'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [server]               # one or two of the spec's areas, e.g. invoicing
spec: ["3.6", "3.7"]         # the docs/SPEC.md section(s)
tests: [server/internal/deal/flags_property_test.go, server/internal/activity/today_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/06
---

## Trigger

Task crm-core/06 builds the next-activity and rotting flags (R-3.6.11) and the due states of
activities (R-3.7.6), which the proposal asks to hold "across time zones" (docs/proposals/crm-core.md §5).

## Decision

- The flags (`nextActivity` with its `due`, `nextActivityMissing`, `idleDays`, `rotting`) and an
  activity's `due` are computed in Go (`server/internal/deal/flags.go`), as pure functions of the stored
  times, now and the reader's `*time.Location`, counting calendar days in that zone. SQL only fetches
  (the next open activity per deal with `DISTINCT ON`), and filters activities by due with the reader's
  today, now and start of tomorrow passed in as parameters.
- The zone is the queries' `tz` (an IANA name, loaded with `time.LoadLocation`; the zone database is
  embedded with `time/tzdata` so the binary does not depend on the host's); `Local` is refused, UTC is
  the default; command answers use UTC.
- The reader takes a clock (`WithClock`), so tests fix now and the properties run in rapid.
- Completing an activity touches its deal (`touched_at`) without bumping its version.

## Alternatives turned down

- Computing the flags in SQL (`AT TIME ZONE` in the queries): harder to test as properties (each case
  needs the database), and the same rules would live twice (SQL for lists, Go for command answers).
- Counting idle days as 24-hour periods: a deal touched late yesterday evening would not be a day old
  this morning, and days across DST changes would be 23 or 25 hours.
- Bumping the deal's version on a touch: an edit open on the deal would conflict with an unrelated
  completed activity.
