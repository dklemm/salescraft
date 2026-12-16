---
title: Agents' autonomy policy applied by the REST adapter until the layer's chain takes it over
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.13"]               # the docs/SPEC.md section(s)
tests: [server/internal/app/agents_test.go, server/internal/httpapi/bearer_test.go]
superseded-by: docs/decisions/2026-12-16-agents-autonomy-policy-in-the-chain-of-the-layer-crmd-serves.md # set later: the file of the decision that replaced it
from: agents/02              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

agents/02 builds the first adapter that authenticates agents (their API tokens). agents/01 left
`command.AutonomyPolicy` out of `command.DefaultChecks()` (decision
`2026-12-16-autonomy-policy-one-category-table-in-policy-go-the-autonomy.md`): wiring it there breaks
tests in `internal/deal` and `internal/workspace`, and agents/03 is to make `PolicyChecks()` the default.
The layer crmd runs is built in `server/cmd/crmd/main.go`, outside agents/02's paths. Without more, an
agent with a token could run `deal.delete` (default `deny`) or `deal.move` (default `propose`).

## Decision

- `app.MountAPI` wraps the runner it is given in `autonomyRunner`: for an agent actor it runs
  `command.AutonomyPolicy` for the command (looked up in the registry) before the layer runs it, so
  `deny` is `403 agent_policy_denied` and `propose` `403 approval_required`, exactly as the layer's check
  would answer. People, integrations and crmd itself pass untouched.
- `httpapi.serveQuery` applies `command.QueryPolicy` to every agent actor (and to any actor carrying a
  policy, which it refuses as an adapter's bug), so a query the agent's policy denies is `403
  agent_policy_denied`.
- When agents/03 puts `AutonomyPolicy` in the layer's default chain, the wrapper only repeats what the
  layer checks; that task may remove it (the REST test keeps the behaviour pinned either way).

## Alternatives turned down

- **Passing `command.WithChecks(command.PolicyChecks()...)` in `cmd/crmd/main.go`:** the right place,
  but outside this task's paths; agents/03 does it in the layer itself.
- **Leaving agents unrestricted until agents/03:** an agent token would run deletes the spec says are
  denied, between two commits of the build; refused on the safe side (agents are untrusted, CLAUDE.md).
- **Checking the policy in the bearer authenticator:** it does not know which command a request runs
  before the body is read, and queries need the query's id; the runner and `serveQuery` do.
