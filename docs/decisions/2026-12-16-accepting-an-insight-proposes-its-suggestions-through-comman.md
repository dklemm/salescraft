---
title: Accepting an Insight proposes its suggestions through the propose path's exported pieces against a late-bound registry
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.13"]               # the docs/SPEC.md section(s)
tests: [server/internal/insight/insight_test.go, server/internal/app/insights_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/06              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

agents/06 builds `insight.accept`: "each suggestion becomes a pending Proposal with `insight_id`, one
event" (docs/proposals/agents.md §3.3), and suggestions are "validated against its command's schema at
creation". A Proposal needs its preview and its business lines, which the propose path gets by running
the command in a savepoint (docs/decisions/2026-12-16-a-proposal-s-preview-is-its-command-run-in-a-savepoint-and-r.md),
and the check chain, the input decoding and the savepoint run are unexported in `server/internal/command`.
The task owns only `server/internal/command/policy.go` of that package.

## Decision

- `server/internal/command/policy.go` exports the propose path's pieces, each a thin wrapper over the
  layer's own code: `Delegates` (a delegating command), `DecodeInput`, `AuthoriseAgent` (the chain
  `PolicyChecks()`, the outreach input checks and the input's validation, as the layer serving agents
  runs them; a `deny` refuses, a `propose` does not) and `Preview` (the handler in a savepoint rolled
  back at the suggestion's expected version: the preview as the event would keep it, the records it
  changes and the Proposal's business lines). Nothing in them writes.
- Package `insight` composes them: a suggestion is checked as a `data` command, no delegating command,
  its input of the command's schema and type, not kept off the event log, its rationale, then
  `AuthoriseAgent` (`insight.ErrInvalidSuggestion` for what no agent can propose); accepting previews
  each and inserts the `proposals` row with `insight_id` in the accepting command's transaction, with
  no event of its own: the accepting command's is the run's one.
- They take the registry, not the layer: `insight.Commands` gets a `func() *command.Registry` that
  `app.Commands` binds to the registry it builds from the same commands, read only when a command runs.
- The layer's in-transaction checks (the outreach rules) are not reachable from there; they run when
  each Proposal is approved (docs/assumptions/agents.md#a41).
- Package `insight` checks each suggestion's input against its command's JSON Schema with huma's own
  validator on a registry of its own (the REST adapter's schema rules for the input's tags; malformed
  ids and amounts are refused by decoding).

## Alternatives turned down

- **`command.CheckSuggestion` and `command.ProposeSuggestion` in `policy.go`, holding the whole
  suggestion logic** (built first, abandoned): their tests live in package `insight`, which owns the
  behaviour, so the `command` package's own coverage fell below the gate's 80% (76.5%); the task may
  not add tests to `command`. The suggestion's rules are the insight's; only the layer's checking and
  previewing stay in `command`.

- **Insert the Proposals from package `insight` without a dry run** (the input shown as fields): no
  preview and no business lines for most commands, so a member of another line would see and could
  approve it; turned down for the same reason as in the preview decision.
- **A layer method (`Layer.ProposeSuggestion`) reached through `Tx`, or a layer handed to the insight
  commands:** needs changes to `command.go`/`layer.go`, outside the task's paths, and a layer built
  after its registry would need a second late binding; it would also run the in-transaction checks.
  Worth doing if the outreach check should refuse a suggestion at acceptance (#a41).
- **Run accepted suggestions through `Layer.Run` from the adapter, one by one:** several transactions
  and several `proposal.create` events, where the proposal asks for one event.
- **Validate the suggestions with the REST adapter's schemas:** `httpapi` exports no validator for a
  command's input; adding one is outside the paths, and its type aliases only refine formats that
  decoding refuses anyway.
