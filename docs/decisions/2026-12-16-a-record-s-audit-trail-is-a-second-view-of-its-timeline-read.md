---
title: 'A record''s audit trail is a second view of its timeline, read from the history query'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents]               # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.11, R-3.13.9]   # the docs/SPEC.md section(s)
tests: [web/src/features/timeline/Timeline.test.tsx, web/e2e/agents.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/15
---

## Trigger

Task agents/15 (left from agents/07 and agents/11): "The audit-trail view reads the history query
agents use (GET /v1/analysis/history, R-3.13.9)". The proposal (docs/proposals/agents.md §3.6) says
crm-core's audit-trail view reads the same query. The record pages had no separate audit-trail view:
the timeline (`GET /v1/timeline`, R-3.7.9) mixes notes, done activities and events.

## Decision

The timeline's History section (web/src/features/timeline/Timeline.tsx) has two tabs: "Everything",
which stays as it was (`GET /v1/timeline`), and "Audit trail", which reads
`GET /v1/analysis/history?entityType=<type>&entityId=<id>&limit=50`, paged by its cursor, and lists each
event: the command in words (the approvals catalogue's), the other records it named, its changes, and
"By <actor>" or "By <agent>, approved by <person>". The audit trail's query is read only when its tab is
opened, and its key sits under the timeline's root so every note or activity write reads it again.

The agents' names come from `GET /v1/agents` (the cache key Settings › Agents uses), read only for owners
and admins, who may list agents (R-3.13.3); the Timeline provides them through a context, so
`useActorName` names an agent there and stays as it was everywhere else.

## Alternatives turned down

- Read the timeline's events from the history query and merge them with `GET /v1/timeline`'s notes and
  activities: two cursors over two orderings to merge on the client, with events the timeline leaves out
  on purpose (notes' and activities' own commands, R-3.7.9) coming back as duplicates. Turned down as
  logic in the client and a second source for one list.
- A separate audit-trail page or tab on each record page: the record pages are outside the task's paths,
  and the timeline is the one component every record page (deal, person, organisation) already shows.
- Add the agent's name to the timeline's and history's `Actor` on the server, so members see it too: a
  server change outside this task's paths; left as a follow-up (members see "An agent").
