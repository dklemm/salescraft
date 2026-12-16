---
title: 'proposals.list reads only each input''s size and summary from the store'
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/store/queries/proposals.sql, server/internal/store/db/, server/migrations/, server/internal/proposal/, server/internal/command/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/13]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [R-3.13.7]             # the docs/SPEC.md section(s)
acceptance: [server/internal/proposal/proposal_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T20:54:00.586Z'
base: 6e183a5d9fc950f677606f2e8541189332b91581
built: '2026-12-16T21:12:59.198Z'
built-tree: 5e15e785e2c0808fb6795776e99d8673dc98fe0a
units: [server-agents, server-store]
blocked-by:
---

## Brief

Left from agents/13 (decision 2026-12-16-proposals-list-leaves-out-the-proposed-input-its-size-and-a-,
which put the store-side half off because the store was outside agents/13's paths; review finding
server-agents#1).
- `proposals.list` answers each proposal without its input (R-3.13.7: `inputBytes` and `inputSummary`
  instead), but `ListLiveProposals` and `ListSettledProposals` (server/internal/store/queries/proposals.sql)
  still select `sqlc.embed(proposals)`, input included, and `proposal.Reader.Proposals` decodes every
  input to summarise it. A page of 200 near-1 MiB inputs moves about 200 MiB from Postgres per call
  and allocates a multiple of that (E9).
- Change the list queries so they never read whole inputs: select the compact size (e.g.
  `octet_length` of the compact input, or an `input_bytes` column stored at propose time) and the
  summary (stored on the propose path, computed with `proposal.Summarize`, or the input only when it is
  under a small size). Keep `inputBytes` and `inputSummary` exactly as they are answered today (the
  existing tests in server/internal/proposal/proposal_test.go and summary_test.go must still pass
  unchanged). A migration that adds columns backfills the existing rows.
- Then drop the note on `Reader.Proposals` that says the rows are still read whole.
- Done: proposal_test.go checks the list against the real database with large inputs, and a test shows
  the list rows carry no input (the generated row types have no `Input` field for the list queries).

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Migration 30: `input_bytes` and `input_summary` are stored generated columns over `input`, computed by
  Postgres functions that mirror `json.Compact`'s size and `proposal.Summarize` byte for byte; adding them
  backfills every row. Decision 2026-12-16-proposals-keep-their-input-s-size-and-summary-in-stored-gene.
- The list queries name every column but `input`; `Reader.Proposals` answers the stored values.
- Tests: `TestListReadsTheStoredSizeAndSummary` (large inputs of every JSON kind, list against get),
  `TestStoredSummaryIsSummarize` (rapid, real database), `TestMigrationBackfillsSizeAndSummary` (rows
  stored at migration 29), `TestListRowsCarryNoInput` and `TestProposalOfRowCopiesEveryColumn`.
- No assumption: nothing user-visible changed.
