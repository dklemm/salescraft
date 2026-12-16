---
title: 'A Proposal''s preview is its command run in a savepoint and rolled back'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.12", "3.13"] # the docs/SPEC.md section(s)
tests: [server/internal/command/propose_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/03              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

agents/03 builds the propose path and `proposals.get` "with a preview: for commands that change a
record, the record as it is now next to the proposed values (each command may implement
`command.Previewer` to name its record; otherwise the input is shown as fields)" (docs/proposals/agents.md
§3.3), and "an agent is never handed a Proposal that is bound to fail" (§3.1). The proposal also needs
the business lines the command touches, for who may see and decide it, which most inputs do not name
(`deal.move` names a deal id only). The feature packages that would implement `Previewer` are outside
the task's paths.

## Decision

The propose path runs the command's handler as the agent, after the in-transaction checks, inside a
savepoint (`pgx` nested transaction) and rolls it back. Its refusal is the agent's answer (no Proposal);
otherwise its output (in its `EventResult` form) and entities are stored as the Proposal's `preview`
(`{result, entities}`) and the entities' business lines join those the input names. An update's output
holds its changes from and to: the record as it was next to the proposed values, without any code per
command. The preview is as of the proposal's making; the approval runs everything again.

## Alternatives turned down

- **`command.Previewer` per command:** code in every feature package for what the handlers already
  compute, and outside this task's paths; without it most proposals would have no lines and no preview.
- **The input as fields only:** says nothing about the record or its lines, so a member of another line
  would see and could approve it.
- **Computing the preview at read time:** a query would run a handler (with its locks) as the agent on
  every read of the queue.
