---
title: Outreach refusals reach the web app as a typed error; the override is asked in the refused dialog
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web, web/agents]      # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.25]             # the docs/SPEC.md section(s)
tests: [web/src/features/outreach/Outreach.test.tsx, web/e2e/outreach.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/12               # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task agents/12 (docs/proposals/agents.md §3.8): the web app has to say which outreach rule refused a
`touch.log`, `prospect_list.add_members` or `outreach_draft.mark_sent`, why, and for which country, and
let a person override it with a reason. The shared `unwrap` of `web/src/api/client.ts` keeps only a
problem's code and detail, so the refusal's own fields (`rule`, `rules`, `reason`, `country`,
`overridable`) were lost before a dialog could show them.

## Decision

- `web/src/features/outreach/api.ts` sends the four outreach commands through `sendOutreach`, which
  posts like `sendCommand` but turns a 403 `outreach_denied` into an `OutreachDenied` (a subclass of
  `ApiError`, so every other caller's handling still applies) carrying the refusal's fields, parsed by
  `denialOf` (property-tested: anything that is not a well-formed refusal is left to `ApiError`).
  `useOutreachCommand` is `useCommand` over it.
- The override is asked inside the dialog that was refused (`useOverride` + `OverrideFields`): the
  dialog keeps what was typed, shows the rule, its explanation and the country, and for a rule people
  may override a required reason; the submit button becomes "Log anyway" / "Add anyway" / "Mark sent
  anyway" and resends the same input with `outreachOverride.reason`. Changing the line or the channel
  forgets the refusal.

## Alternatives turned down

- Widening `unwrap`/`ApiError` in `api/client.ts` to keep every problem's extension fields: the file is
  shared by every feature and outside the task; a typed error for the one refusal that has fields to
  show keeps the change local.
- A separate "Override" dialog opened from the refusal: it would have to carry the first dialog's
  input across, and the person loses sight of what they were about to send.
- Checking eligibility in the client before sending: clients hold no business logic (CLAUDE.md); the
  server's refusal is the only source, and the page's eligibility chips only display what the server
  computed.
