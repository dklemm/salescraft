---
title: 'Outreach overrides recorded beside the event in event_outreach_overrides, from in-transaction checks; the override stays the input''s field'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.12", "3.14", "4.4"] # the docs/SPEC.md section(s)
tests: [server/internal/command/txcheck_test.go, server/internal/store/events_test.go, server/internal/store/isolation_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/01              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building agents/01 (docs/proposals/agents.md §3.1): "`events` gains `outreach_override jsonb` (the
reason and the rules it overrode)", and "Options gain ... `OutreachOverride` (a person's written reason)
... REST carries them in the headers `CRM-Rationale` and `CRM-Outreach-Override`". inbound/01 had already
built the override as a field of the outreach inputs (`outreachOverride: {reason}`,
`command.OutreachOverridden`) and left the reconciliation to agents/01 and agents/05
(docs/decisions/2026-12-15-outreach-hook-outreachtargets-on-the-input-enforced-when-the.md).

## Decision

- **The override stays the outreach input's own field** (`outreachOverride: {reason}`), as built and
  published in api/openapi.yaml; `command.Options` gains only `Rationale` (an agent's reason, at most
  2,000 characters of UTF-8 text, else `422 invalid_rationale`). One place carries the override: the
  request body over REST, which the event's arguments record; MCP needs none (agents never override).
- **In-transaction checks** (`command.TxCheck`, `command.WithTxChecks`) run inside the tenant
  transaction after the idempotency lookup and before the handler, in order, first refusal wins; a
  replay runs none. They get a `Tx` that can `RecordOutreachOverride(rules...)`; the handler's `Tx`
  cannot (a bug if it tries).
- **The record lives beside the event**, in the tenant table `event_outreach_overrides` (`event_id`,
  `reason`, `rules text[]`; append-only, RLS, isolation fixture), written by the layer right after the
  event, in the same transaction, with the reason taken from the input. The layer refuses, as a bug,
  an override recorded for anything but a person holding `outreach_override` whose input carries one,
  so an agent's run can never be written as overridden whatever a check does.
- `TestOnlyTheLayerWritesEvents` covers the new query and table as it covers `events`.

## Alternatives turned down

- **A column `events.outreach_override`** (the proposal): `db.Event` is the generated row of `SELECT *
  FROM events`; the event helpers of the workspace and auth tests read ten named columns into it by
  position, so a column breaks packages this task does not own, and almost every event would carry a
  null. A side table, like `event_lines`, keeps the event row and its readers unchanged; the audit trail
  joins it (agents/05 and the timeline).
- **`Options.OutreachOverride` from a `CRM-Outreach-Override` header** (the proposal): a second carrier
  of the same reason beside the published input field, with a rule for when both are sent; turned down
  for one source (E1). The proposal's MCP side needs none.
- **The check returning the override** instead of recording it on the `Tx`: changes the `TxCheck`
  signature the proposal fixes, for no gain.
