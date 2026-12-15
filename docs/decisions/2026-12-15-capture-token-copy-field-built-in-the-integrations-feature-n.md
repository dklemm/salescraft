---
title: 'Capture token copy field built in the integrations feature, not the design system'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web, inbound]         # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.19]             # the docs/SPEC.md section(s)
tests: [web/src/features/integrations/CaptureTokens.test.tsx] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/05             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/05 (Settings › Integrations, part 1) shows a new capture token once "in a copy field"
(docs/proposals/inbound.md §3 "Web"). The design system (`web/src/ui/`) has no copy field and no copy
icon, and `web/src/ui/` is outside the task's paths.

## Decision

`web/src/features/integrations/CopyField.tsx` composes the design system's `FormField`, `TextInput`
(read-only, selected on focus) or `Textarea` (read-only, unwrapped, for the `curl` example), and
`Button`: the button names what it copies ("Copy token"), shows "Copied" for 2 s with the `Check` icon,
and a visually hidden `role="status"` says "Copied to the clipboard." or, when
`navigator.clipboard.writeText` is refused (insecure context, denied permission), to copy by hand. It
uses tokens only. The ingest keys of step 06 reuse it from the same folder.

## Alternatives turned down

- A `CopyField` in `web/src/ui/base/`: the right home once a second feature needs one, but outside this
  task's paths; moving it there later is a plain refactor.
- A `<pre>` code block for the `curl` example: a focusable scrolling `<pre>` needs a tabindex on a
  non-interactive element (jsx-a11y refuses it); a read-only textarea is focusable, scrolls and selects.
- An icon-only copy button: the design system's icon set has no copy icon (`ui/base/Icon.tsx`).
