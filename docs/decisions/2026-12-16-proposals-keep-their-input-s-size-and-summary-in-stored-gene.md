---
title: 'Proposals keep their input''s size and summary in stored generated columns computed by Postgres functions'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.13"]               # the docs/SPEC.md section(s)
tests: [server/internal/proposal/proposal_test.go, server/internal/proposal/reader_internal_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/14              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task agents/14 (review finding server-agents#1, left from
2026-12-16-proposals-list-leaves-out-the-proposed-input-its-size-and-a-): `proposals.list` answered each
proposal without its input, but `ListLiveProposals` and `ListSettledProposals` still read every input
whole and the reader decoded each to summarise it: a page of 200 near-1 MiB inputs moved about 200 MiB
from Postgres per call (E9). The brief: the list queries never read whole inputs; `inputBytes` and
`inputSummary` stay exactly as answered before; a migration that adds columns backfills the rows.

## Decision

- Migration 30 adds `proposals.input_bytes integer` and `proposals.input_summary json`, both `GENERATED
  ALWAYS AS (...) STORED NOT NULL`, computed from `input` by Postgres functions:
  `app_json_compact_size(jsonb)` (the size of the jsonb's text without the spaces of ": " and ", ",
  what `json.Compact` gave) and `app_proposal_input_summary(jsonb)` (what `proposal.Summarize` writes:
  strings over 200 characters cut to 199 and "…", arrays to their first 20 items, object keys in byte
  order, strings escaped as `encoding/json` does, `<`, `>`, `&`, U+2028, U+2029 included). `json`, not
  `jsonb`, keeps the summary's bytes exactly as written.
- The list queries name every column but `input`, so their generated row types have no `Input`; the
  reader answers the stored size and summary. `proposal.Summarize` stays the reference: a property test
  against the real database (`TestStoredSummaryIsSummarize`) pins the database's size and summary to
  `json.Compact` and `Summarize` byte for byte, and `TestListRowsCarryNoInput` fails when a list row
  reads the input or misses another column.
- The plpgsql functions are `IMMUTABLE` and `SET search_path FROM CURRENT`, so a restore (which runs with
  an empty search_path and recomputes generated columns) still finds them.

## Alternatives turned down

- **Compute in Go on the propose path and pass the values to `InsertProposal`:** one implementation of
  the rule, but `server/internal/insight` (accepting an insight) inserts proposals too and is outside
  agents/14's paths, so its rows would have no summary; and a SQL migration cannot run Go to backfill
  the rows already stored, so the rule would need a SQL version anyway.
- **A trigger instead of generated columns:** the same functions, but more code, an UPDATE grant or a
  security-definer path to keep in step, and the columns could drift from the input; generated columns
  cannot.
- **Compute the size and summary in the list queries (no stored columns):** no wire transfer of inputs,
  but Postgres would still detoast and walk every input on every list call.
- **Select the input only when it is small:** the list would still decode inputs in Go and the row type
  would keep `Input`.

## Conventions taken during the build

- The 200-character and 20-item limits are written in both `summary.go` and migration 30; changing the
  rule is a new migration that redefines the function and the columns (the property test fails until
  both agree).
