---
title: 'Approving a Proposal runs its command by delegation in the command layer, one event'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.12", "3.13"] # the docs/SPEC.md section(s)
tests: [server/internal/proposal/approve_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/03              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

agents/03: `proposal.approve` is "a registered command the layer runs specially, so that one approval
is one event" (docs/proposals/agents.md §3.1): re-checked as the agent at that moment, with the stored
version, writing the proposed command's event with `approved_by`.

## Decision

`command.DefineDelegating(info, delegate, finish)` defines a command whose handler hands the layer a
`command.Delegation` (the actor to run as, the command, its stored input and version, entities to add).
In the same transaction the layer validates the delegation's actor (an agent approved by the runner),
decodes the input, runs the check chain and validation for it (the policy passes: `ApprovedBy` is set),
its in-transaction checks and its handler at the stored version, writes that command's event (the
run's only one, naming the proposal too), then calls `finish` (which marks the Proposal approved with the
event) and stores the person's idempotency key with `finish`'s output. `proposal.approve` is the only
delegating command; package `proposal` reads the agent's current status and line access to build its
actor.

## Alternatives turned down

- **`proposal.approve` writing its own event and the command's:** two events for one command, against
  §3.12.
- **The proposal package calling the proposed command's handler itself:** it would have to repeat the
  layer's checks, validation and event writing, and handlers are unexported in the registry.
- **Approval as a method of the layer outside the registry:** REST and MCP expose the registry; a
  second entry point would need its own adapters.
