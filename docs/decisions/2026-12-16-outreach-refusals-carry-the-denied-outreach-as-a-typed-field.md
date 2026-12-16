---
title: Outreach refusals carry the denied outreach as a typed field of command.Error
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [outreach, agents]     # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §3.14 R-3.14.7, docs/SPEC.md §5.3]                     # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/problem_test.go, server/internal/outreach/enforce_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/05              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task agents/05 (docs/proposals/agents.md §3.7): a denied outreach is `403 outreach_denied` with
"`rule`, `reason`, `channel`, `country` in the problem body and the MCP error (§5.3)". Until now a
`*command.Error` held only a kind, a code and a detail, and the REST adapter wrote only those.

## Decision

`command.Error` gains one optional field, `Outreach *command.OutreachDenied` (the first denied
target's rule, every denying rule, the reason, the channel, the country, whether a person may override
it, the line and the person or organisation), set only by `command.OutreachRefusal`, which the outreach
rules' in-transaction check (`outreach.Enforcer`) returns. Adapters render it: REST writes an
`httpapi.OutreachProblem` (the Problem's fields plus `OutreachDenied`'s), and the OpenAPI 403 of every
command whose input implements `command.OutreachScoped` names that schema; MCP (agents/09) reads the same
field for its error. `Error.Is` still matches on kind and code only.

## Alternatives turned down

- **A generic `map[string]any` of extensions on `command.Error`:** untyped, so the OpenAPI schema
  could not be derived from it and a field could be misspelt between the check and the adapters.
- **An error type of its own in package outreach:** httpapi and the MCP adapter would have to import
  outreach (a feature package) to render it, and `errors.AsType[*command.Error]` in every adapter would
  no longer see the refusal's kind and code.
- **Encoding the fields in `Detail`:** clients and agents would have to parse prose to find the rule.
