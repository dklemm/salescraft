---
title: 'Agents'' autonomy policy in the chain of the layer crmd serves through (app.NewLayer), not in DefaultChecks'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.12", "3.13"] # the docs/SPEC.md section(s)
tests: [server/internal/app/agents_test.go, server/internal/app/proposals_test.go, server/internal/command/policy_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/03              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

agents/03's brief: make `command.AutonomyPolicy` part of the default check chain, give the agents of the
tests in `internal/deal` and `internal/workspace` that it breaks explicit overrides, and remove
agents/02's stopgap `app.autonomyRunner` (decision
`2026-12-16-agents-autonomy-policy-applied-by-the-rest-adapter-until-the.md`), "or pass
WithChecks(PolicyChecks()...) in server/cmd/crmd/main.go, so every adapter (MCP too) gets it".
Putting it in `DefaultChecks` breaks three more tests outside the task's paths, whose agents run
commands without a policy: `internal/activity/actors_test.go` (TestAgentAndSystemActors: `note.delete`,
default `deny`), `internal/contact/review_rules_test.go` (TestAgentsDoNotLoosenOutreach:
`relationship.delete`) and `internal/csvimport/commands_test.go` (TestImportRefusals: `import.run`,
default `propose`, which now needs a stored agent).

## Decision

- `command.DefaultChecks()` stays role, integration scope, business lines; `command.PolicyChecks()` is
  it followed by `AutonomyPolicy`.
- `app.NewLayer(st, reg, opts...)` builds the layer with `WithChecks(PolicyChecks()...)` first;
  `cmd/crmd/main.go` builds the one layer every adapter (REST now, MCP with agents/09) runs on with it.
  `app.autonomyRunner` is removed: the layer's own check answers, and `propose` becomes a Proposal.
- The REST tests build their layer with `app.NewLayer`, so a deny and a proposal over REST pin it.
- A later task that owns the three tests above can make `PolicyChecks` the default and give their
  agents overrides; the tests of `internal/deal` and `internal/workspace` were left as they are, since
  nothing breaks them now.

## Alternatives turned down

- **`AutonomyPolicy` in `DefaultChecks`, as the brief preferred:** breaks the three tests above, which
  this task may not edit.
- **A nil `*AgentPolicy` meaning "no policy":** would let those tests pass, but an adapter forgetting
  to read the policy would then give an agent everything; the spec says no policy is the defaults.
- **Keeping `autonomyRunner`:** it applies the policy on REST only, and cannot make a Proposal (it has
  no transaction).
