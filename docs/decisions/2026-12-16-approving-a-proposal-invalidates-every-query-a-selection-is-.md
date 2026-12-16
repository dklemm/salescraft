---
title: Approving a proposal invalidates every query; a selection is approved one command at a time
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web, web/agents]      # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.24, R-5.1.15]   # the docs/SPEC.md section(s)
tests: [web/src/features/approvals/Approvals.test.tsx, web/e2e/agents.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/11
---

## Trigger

Building the Approvals queue (task agents/11): an approved proposal runs any data command the agent
proposed (a deal move, a merge, a lead conversion, a note), so the screen that approves it cannot know
which cached reads the run changed. `Shift+A` approves a selection, and the spec (R-3.12.5) has no bulk
approve command.

## Decision

- `useApprove` (`web/src/features/approvals/api.ts`) invalidates every query once an approval settles; rejecting changes only the proposal, so it invalidates the proposals'
  queries alone.
- Approving a selection runs one `proposal.approve` after the other (`approveEach`), so one refusal
  stops none of the others; each outcome is kept by proposal and said on its row, the refused ones stay
  selected, and the queries are invalidated after each, as for one.

## Alternatives turned down

- Invalidate a fixed list of keys per proposed command: a table in the client of what each command
  changes is business logic the client must not hold, and goes stale with every new command.
- Read the proposal's preview entities and invalidate only those records' queries: lists, counts and
  boards that hold the records would stay stale.
- Approve a selection in parallel: the commands may touch the same record (two moves of one deal), so the
  second would fail on a version conflict it would not meet in order; and the server sees a burst for
  no gain at the sizes a person selects.
- A bulk approve command on the server: not in the spec; one command per proposal keeps one event and
  one transaction per approval (R-3.12.5).
