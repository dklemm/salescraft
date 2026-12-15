---
title: 'Palette search results follow the palette''s field through its input events, each result found by the typed text'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web]                  # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.16, R-5.1.5]    # the docs/SPEC.md section(s)
tests: [web/src/features/search/SearchPalette.test.tsx, web/e2e/crm-core/today-search.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/12            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/12 puts global search in the command palette (docs/proposals/crm-core.md §3.5: "Ctrl/Cmd+K
opens the palette: results grouped by kind as you type (debounced 150 ms), Enter opens"). The palette
(`web/src/ui/command/`, design-system) offers screens only its command registry
(`useRegisterCommands`); it does not tell them what is typed, and it ranks and filters every command
with cmdk's own matching. The task owns `web/src/features/search/`, not `web/src/ui/command/`.

## Decision

- `features/search/SearchPalette.tsx` follows what is typed in the palette by listening, on the
  document, to the `input` and `focusin` events of the palette's field (`[cmdk-root] input`, the
  attribute `CommandProvider` already uses to find the palette), so it starts empty each time the
  palette opens.
- It asks `GET /v1/search` with the cleaned term once typing pauses for 150 ms (keeping the last answer
  while the next is on its way) and registers the people, organisations and deals found as commands
  under their own headings.
- Each result carries the text typed as one of its keywords, so cmdk always counts it as a match: the
  server's matches (a near spelling, an email or phone, a domain) would otherwise be hidden by cmdk's
  subsequence matching of the label.

## Alternatives turned down

- **A query API in `ui/command` (`usePaletteQuery`, or a search source the palette calls):** the
  cleaner seam, and the one to move to if more screens need the typed text; outside this task's paths,
  so not taken now (a follow-up can swap `usePaletteText` for it without changing the results' code).
- **A second, search-only palette in `features/search`:** a second dialog on another chord, and a
  second cmdk (only `ui/command` may import it, docs/decisions "Command palette: cmdk inside our
  Dialog…"); two palettes for one ⌘K is worse for people.
- **Leaving cmdk's matching to filter the results:** hides the typo-tolerant matches the server finds
  (R-3.3.9), which is the point of the search.

## Conventions taken during the build

- Results are grouped "People", "Organizations", "Deals"; a closed deal's label says how it ended
  ("Acme pilot (Won)").
