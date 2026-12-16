---
title: 'The import picks its file through a transient file input, not a design-system control'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web/inbound]          # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-5.1.20]
tests: [web/src/features/import/ImportWizard.test.tsx, web/e2e/import.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/10
---

## Trigger

The import wizard (task inbound/10, R-5.1.20) needs the person to choose a CSV file. The design system
(`web/src/ui/`) has no file control. The lint config forbids raw form controls in features, and
`web/src/ui/` is not among the task's paths.

## Decision

`web/src/features/import/filePicker.ts` exports `chooseFile(accept)`. When a design-system Button labelled
"Choose a file" is clicked, it does the following:

- It creates a hidden `<input type="file" data-file-picker>` in the document's body. No React element
  renders it.
- It clicks the input, so the browser's own file chooser opens inside the same user gesture.
- It resolves with the file chosen on `change`, or with `null` on `cancel`.
- It then removes the input.

The drop zone around the button takes a dropped file as a pointer shortcut. The keyboard and screen
readers only ever meet the Button.

Tests:

- Vitest uploads through `input[data-file-picker]` (`user.upload`) and checks that the input is gone
  afterwards.
- The journey `web/e2e/import.spec.ts` picks the file through Playwright's `filechooser` event in
  Chromium, Firefox and WebKit.

## Alternatives turned down

- **A FileInput component in `web/src/ui/base`.** This is the cleaner home if a second feature needs file
  choice. It is outside this task's paths, so it was not built here. Moving `chooseFile` behind a
  design-system component later changes no behaviour.
- **A raw `<input type="file">` in the feature, with a lint suppression.** Turned down because it weakens
  the "no raw controls in features" rule for one page. A visually hidden input in the tab order would
  also need its own focus and label handling, which the Button already gives.
- **`React.createElement('input', …)` to get past the lint rule.** Turned down because it obeys the rule's
  letter while breaking its intent.
