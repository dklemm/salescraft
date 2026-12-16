---
title: The query tool runs on the raw extended protocol inside a row_to_json wrapper that bounds rows and bytes on the server
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents/analysis]      # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-3.13.10]                     # the docs/SPEC.md section(s)
tests: [server/internal/analysis/query_test.go, server/internal/analysis/query_security_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/08              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building task agents/08: the `query` tool runs SQL a caller wrote, as `crm_query`, one statement, at
most 1,000 rows and 1 MiB, within 5 s, and "the SQL text is never logged (it may hold personal data)"
(docs/proposals/agents.md §3.6, §3.9).

## Decision

- `store.ReadAnalytics` sets the transaction up through pgx (workspace, `app.line_scope`,
  `statement_timeout`, `search_path = analytics`, the role check, `SET LOCAL ROLE crm_query`) and hands
  the caller the raw `*pgconn.PgConn`; the caller's SQL goes only through it, over the extended protocol
  (Parse refuses a second statement), so it never passes pgx's tracer (otelpgx would put the statement
  text in a span). The connection is reset (`SET SESSION AUTHORIZATION DEFAULT`, `RESET ALL`,
  `pg_advisory_unlock_all()`, then checked to be `crm_app`) before it returns to the pool, and closed
  when the reset fails.
- The caller's SQL is described first (`Prepare` of `SELECT * FROM (<sql>) AS q`: its columns, types
  and the number of parameters, which must match) and then run inside a wrapper: each row as
  `row_to_json(q.*)` (the columns' order and duplicate names kept), `LIMIT 1001`, a running sum of the
  rows' JSON sizes and the row count as window functions, and only the rows within 1 MiB sent, the first
  always (without its value when it alone is over), so the server never sends more than the limits
  whatever a row's size. Parameters go as text with unspecified types: Postgres types them from the SQL.
- The span (`analysis query`) and the metric (`crm_analysis_query_duration_seconds{outcome}`) carry the
  outcome, the row count and the truncation only.

## Alternatives turned down

- **pgx `Query` with the default tracer:** the SQL text would reach the traces.
- **Limiting the size in Go only:** pgconn reads a whole DataRow into memory, so one row of a gigabyte
  (`repeat('x', 1e9)`) would be held by crmd before any check.
- **Rows as Postgres text values with the column types beside them:** every client would parse arrays,
  booleans and numbers from Postgres's text forms; `row_to_json` gives JSON values directly.
- **A SQL parser that allow-lists statements:** turned down in the proposal (§4).

## Conventions taken during the build

- Trailing semicolons and space are dropped (the SQL runs as a subquery), and the SQL sits on lines of
  its own in the wrapper, so a trailing `--` comment ends with its line.
- What Postgres refuses is `422 query_invalid` with its message (and hint), except the classes of
  failures of the server or the database (08, 40, 53 but 53400, 55, 57 but 57014, 58, F0, XX), which are
  500s; 57014 (the statement timeout) and our own deadline are `422 query_timeout`.
