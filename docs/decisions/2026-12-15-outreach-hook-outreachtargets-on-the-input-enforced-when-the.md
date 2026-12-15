---
title: 'Outreach hook: OutreachTargets on the input, enforced when the registry is built'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound, outbound, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.14", "3.12"]       # the docs/SPEC.md section(s)
tests: [server/internal/command/outreach_test.go, server/internal/command/integration_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/01             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building inbound/01 (docs/proposals/inbound.md §3, "Integration principals and the command layer"): the
outreach hook that the agents proposal's outreach-rule check (docs/proposals/agents.md §3, step 05)
will read. The two proposals name it differently: inbound says `Outreach() []OutreachTarget` and an
override field that inputs carry; agents says `OutreachTargets() []Target` and an override passed in
`Options` from a header.

## Decision

- An outreach command's input implements `command.OutreachScoped`, whose method is
  `OutreachTargets() []command.OutreachTarget` (`BusinessLine`, `Person` or `Organisation`, `Channel`
  one of `command.Channels`): the agents proposal's name, since its check is the reader, with the
  inbound proposal's target type.
- `command.OutreachCommands` lists the outreach commands (`touch.log`, `prospect_list.add_members`);
  `command.NewRegistry` returns `ErrOutreachUnscoped` for one whose input does not implement the
  interface, so the server cannot start with the hook forgotten (the app's registry is built at
  start), rather than only a test noticing.
- The layer checks the targets after the input's own validation: an incomplete target (no line, not
  exactly one of person and organisation, a nil id, an unknown channel) is a bug, not a client error.
- The override is `command.OutreachOverride{Reason}` held by the input as an optional field and exposed
  through `command.OutreachOverridden`; the layer validates it (not blank, at most 1,000 characters)
  before the input's own rules, and the event records it with the arguments. Nothing else reads it
  until the outreach-rule check exists.
- Integration principals: `command.ActorIntegration` with `Actor.Scope`; `IntegrationScope` sits in
  `DefaultChecks` between `RolePermission` and `BusinessLineAccess`; the database's actor-kind list
  is `app_actor_kind_ok` everywhere (migration 12 points the `events` and `idempotency_keys` CHECKs at
  it, so the next kind changes one function).

## Alternatives turned down

- `Outreach()` as the method name (inbound proposal): ambiguous on an input, and the agents proposal,
  whose check reads it, names it `OutreachTargets`.
- A registry test in the app package only: the command package cannot list the app's commands, and a
  check at registry construction holds for every registry, tests' and the server's.
- The override in `command.Options` from a `CRM-Outreach-Override` header (agents proposal): left to
  agents/01 and agents/05 to reconcile; the inbound proposal asks for the field now and says the API
  records the reason in the event, which the arguments do without a new column.
- Widening the two CHECKs with their own copy of the list again: a third place to change for the next
  kind.
