---
title: 'Autonomy policy: one category table in policy.go, the AutonomyPolicy check joins the default chain with the propose path'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["2", "3.12", "3.13"]  # the docs/SPEC.md section(s)
tests: [server/internal/command/policy_test.go, server/internal/command/registry_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/01              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building agents/01 (docs/proposals/agents.md §3.1, step 1): the policy defaults table, the agent-policy
check and the `agent_auth` permission.

## Decision

- `server/internal/command/policy.go` holds the one table mapping every data command and every query
  to a category (`read`, `note`, `activity`, `lead_create`, `enrich`, `move`, `value`, `close`,
  `convert`, `merge`, `delete`, `other`), each category its default (§3.13); a name without an entry is
  `other` → `propose`. `TestPolicyTableCoversTheServer` (registry_test.go) builds `app.Commands` and
  `app.Queries` and fails on a data command or query without an entry, an entry naming neither, or a
  query outside `read`.
- `Actor.Policy *AgentPolicy` (agent name, overrides by name; agents only, nil = the defaults; a
  propose override of a read or an unknown policy is an adapter bug), deep-copied per run.
- The check is `command.AutonomyPolicy` (the type took the name `AgentPolicy`): agents' `data`
  commands only; deny → `403 agent_policy_denied` ("deal.delete is denied for agent Triage (policy)"),
  propose → `command.ErrProposeInstead` (`403 approval_required` until agents/03 turns it into a
  Proposal); a run with `ApprovedBy` skips it. `command.QueryPolicy` is the same for queries, for the
  adapters.
- **Not yet in `DefaultChecks`**: `command.PolicyChecks()` is the chain with it. Wiring it into the
  default chain makes the existing tests of `internal/deal` (an agent creates and moves deals) and
  `internal/workspace` (an agent runs a test command) fail, and those packages are outside agents/01's
  paths. No adapter builds an agent actor before agents/02, so nothing changes for users meanwhile;
  agents/03 (the propose path, which owns the layer) makes `PolicyChecks` the default and gives those
  tests' agents the policy they need.
- `agent_auth` (`command.PermAgentAuth`) is held by every agent whatever its role, and by crmd itself;
  no person and no integration holds it. It is not governed by the autonomy policy.

## Alternatives turned down

- **A category on each `command.Info`** instead of one table: spreads the policy over every feature
  package and gives queries (which are not commands) no place; the proposal asks for one table.
- **Applying the policy only when the actor carries one** (so agents without a policy pass): an adapter
  that forgets to load the policy would give an agent everything; the nil policy is the defaults.
- **Editing the deal and workspace tests in this task**: outside its paths (the hook refuses them).
