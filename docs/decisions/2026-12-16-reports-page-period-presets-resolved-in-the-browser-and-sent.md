---
title: 'Reports page: period presets resolved in the browser and sent as dates'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports]              # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.27, R-3.16.5]   # the docs/SPEC.md section(s)
tests: [web/src/features/reports/filters.test.ts, web/src/features/reports/Reports.test.tsx] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: reports/06             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building the Reports page (task reports/06, docs/proposals/reports.md §3.5): the filter bar offers period
presets (this month, last month, this quarter, last quarter, this year, last 12 months, custom), but the
report API (R-3.16.5) takes only `from`, `to` (calendar days) and `tz`, defaulting to this quarter.

## Decision

The page keeps the preset's name in the address (`?period=last-month`, so a bookmark stays relative to
the day it is opened) and resolves it in the browser into `from` and `to` around today on the reader's
clock (`web/src/features/reports/filters.ts`, `presetRange`: pure calendar arithmetic on YYYY-MM-DD days,
no time zone), sending them with the reader's IANA zone as `tz`. The server still reads the days in `tz`
and cuts the buckets (R-3.16.5), so no zone arithmetic happens in the browser. The same days go to the
deals behind a figure, so a drawer lists exactly the deals its figure counts.

## Alternatives turned down

- Presets as a server parameter (`period=last-month`): one more input on five queries and their MCP
  tools for what is a convenience of one screen; the reports' contract is days.
- Sending nothing for the default and letting the server pick this quarter: the drawers then need the
  same days, and the page would have to read them back from the answer before it could open one.
- Absolute days in the address for every preset: a bookmarked "last month" would freeze on the day it
  was saved.
