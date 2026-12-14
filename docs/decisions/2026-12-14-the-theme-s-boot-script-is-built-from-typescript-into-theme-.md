---
title: 'The theme''s boot script is built from TypeScript into /theme.js'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [ux]                   # one or two of the spec's areas, e.g. invoicing
spec: ['5.1']                # the docs/SPEC.md section(s)
tests: [web/src/ui/theme/theme.test.ts] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/01       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task design-system/01 builds the theme switch's "before first paint" part: docs/proposals/design-system.md
§3.1 puts the rule in `web/public/theme.js`, a classic script of its own (the CSP allows no inline
script, R-4.2.3), loaded from `<head>` ahead of the stylesheet. A hand-written JavaScript file in
`web/public/` cannot pass the gate's lint: ESLint runs typescript-eslint's type-checked rules over
every `.js` file, and a file outside the TypeScript project fails to parse ("not found by the project
service"); the ESLint and TypeScript configs are not this task's to change.

## Decision

- The boot script's source is `web/src/ui/theme/boot.ts`, inside the TypeScript project: type-checked,
  linted, formatted and covered like the rest. It stays self-contained (no import or export) and
  follows `theme.ts`'s rule ("light" or "dark" pins the theme, anything else follows the system);
  `theme.test.ts` runs both on arbitrary stored values (fast-check) and with storage blocked.
- A small Vite plugin in `web/vite.config.ts` (`themeBoot`) builds it into `dist/theme.js`: an entry
  chunk of its own with a fixed, unhashed name (crmd answers it `no-cache` with an ETag, R-4.2.2),
  refused by the build if it gains an import or export (a classic script cannot have them); in
  development it answers `/theme.js` with the transformed source. It injects
  `<script src="/theme.js"></script>` first in `<head>` after Vite's own HTML processing, which would
  otherwise warn that a classic script cannot be bundled.
- The result is minified ES2023 without modules, about 130 bytes.

## Alternatives turned down

- `web/public/theme.js`, hand-written, as the proposal sketched: fails lint as above; making it pass
  needs ESLint (and possibly TypeScript) config changes outside the task, and leaves the file without
  type checking.
- A `tsconfig.json` in `web/public/` so the project service finds the file: it would be copied into
  the build and served.
- Inline script with a hash in the CSP: the CSP stays free of inline script (R-4.2.3).
- A module script (`type="module"`): deferred, so it may run after first paint, the flash this exists
  to prevent.
- Sharing the rule by importing `theme.ts` into the boot script: the output would be a module or need
  a separate IIFE build; the property test pins the two instead.

## Conventions taken during the build

- The script is injected before `<meta charset>` (Vite's `head-prepend`); the charset declaration stays
  well within the first 1024 bytes.
