---
title: 'The list page reads its list from GET /v1/prospect-lists, and bulk member commands go in batches of 500'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web, inbound]         # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.21, R-3.11.5]   # the docs/SPEC.md section(s)
tests: [web/src/features/lists/Lists.test.tsx, web/src/features/lists/api.property.test.ts] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/12             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/12 (the Lists UI) needs a list's name, line, channel, version and counts on `/lists/<id>`.
The API built by inbound/11 has `GET /v1/prospect-lists` (every list the reader may see, with counts)
and `GET /v1/prospect-lists/{id}/members`, but no query of one list; `server/` and `api/` are outside
the task's paths. The bulk member commands (`prospect_list.set_member_status`, `remove_members`) take
at most 500 member ids each (R-3.11.3).

## Decision

- `useProspectList(id)` in `web/src/features/lists/api.ts` reads `GET /v1/prospect-lists?archived=true`
  (every line the reader may see, archived lists included) and picks the list by id; a list the answer
  does not hold is "not available" (the server's `404 prospect_list_not_found` for a list of a line the
  reader may not work in, R-2.6, shows the same way). It shares the lists' cache key, so every list
  command reads it again.
- A bulk status change or removal over more than 500 chosen members sends one command per 500 ids
  (`batches()`), one after another; a refusal stops the rest and is said in the dialog. Each command is
  its own transaction and event, as the API defines them.

## Alternatives turned down

- A `GET /v1/prospect-lists/{id}` query: the cleaner read (one row, not every list), but a server and
  API change outside this task; worth adding when a workspace's lists grow into the hundreds. The page
  then switches its one hook.
- Refusing a choice of more than 500 members in the page: the table only holds members loaded 50 at a
  time, so the case is rare, but batching costs a loop and keeps the limit a server detail.
