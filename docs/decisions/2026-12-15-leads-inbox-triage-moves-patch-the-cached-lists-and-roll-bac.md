---
title: 'Leads inbox: triage moves patch the cached lists and roll back on refusal; keyboard triage follows the focus'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound, ux]          # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.18]             # the docs/SPEC.md section(s)
tests: [web/src/features/leads/Leads.test.tsx, web/src/features/leads/triage.property.test.ts, web/src/features/leads/moves.property.test.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/03             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building inbound/03 (the leads inbox): docs/proposals/inbound.md §3 "Web" asks for "optimistic updates
with rollback on `409`; the version travels as `If-Match`" and keyboard triage (`j`/`k` move, `Enter`
opens the drawer, single-key actions on the current lead).

## Decision

- The triage moves (qualify, reopen, disqualify, assign) go through one hook, `useLeadMove`
  (`web/src/features/leads/api.ts`): TanStack Query's `onMutate` patches every cached leads list with a
  pure `patchList` (the lead takes its new status or owner, and leaves a list whose tab or owner filter
  it no longer matches), `onError` undoes only this move (pure `placeOf` and `restoreList`, property-tested: the
  lead goes back where it was, as it was, and another move still waiting for the server keeps its effect), `onSettled` reads the leads, counts,
  timelines, deals and contacts again. Any refusal rolls back, not only a `409`: whatever the server
  refused did not happen. Conversion is not optimistic: it waits for the deal it opens.
- Keyboard triage keeps the current lead as state; `j`/`k` set it and move the DOM focus to the lead's
  title button, so Enter (the button's own) opens the drawer, and no page-wide Enter shortcut takes Enter
  from other buttons. A lead that leaves the list hands its place to the one that took it (pure `step`
  and `follow`, `web/src/features/leads/triage.ts`, property-tested), and the focus follows only when it
  had fallen to the page. Only a lead leaving the same list hands its place on: when the tab, a filter or
  the search changes, the current lead stays only if the new list has it, else none is current.
- The single-key actions are palette commands registered while the page shows (the shell's one sequence
  matcher, docs/decisions/2026-12-15-command-palette-cmdk-inside-our-dialog-one-provider-own-sequ.md);
  their `run` reads the latest actions from a ref, so the commands change only with the current lead.

## Alternatives turned down

- A `data-current` row attribute and a page-wide Enter shortcut: `Table` (ui/data, outside the task)
  takes no row attributes, and a global Enter would also fire on a focused filter or "Show more".
- `setQueryData` on the one list shown only: other tabs' cached lists would show the lead in its old
  place until read again.
- Writing back whole-list snapshots on a refusal (the first build): with two moves in flight, refusing the
  first also undid the second, still pending, and refusing the second hid the first again (review
  web-inbound#5).
- Rolling back only on `409`: a 403 or 422 leaves the screen showing a move that never happened.
