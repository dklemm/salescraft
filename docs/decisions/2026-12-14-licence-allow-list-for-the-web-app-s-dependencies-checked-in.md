---
title: 'Licence allow-list for the web app''s dependencies, checked in the gate'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [quality]              # one or two of the spec's areas, e.g. invoicing
spec: ['4.2']                # the docs/SPEC.md section(s)
tests: [web/src/test/licences.test.ts] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/01       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

docs/proposals/design-system.md §4 "Licences": the web tooling decision
(docs/decisions/2026-12-14-web-app-tooling-typescript-5-9-eslint-10-with-a-jsx-a11y-pee.md) allowed MIT,
Apache-2.0 and BSD-3-Clause, but nothing enforced it, and the lockfile already held other licences
(BSD-2-Clause, 0BSD, BlueOak-1.0.0, MPL-2.0, CC-BY-4.0, Python-2.0, CC0-1.0). The design system adds ISC
(lucide-react), OFL-1.1 (the Inter font) and MPL-2.0 (`@axe-core/playwright`, dev). Step 01 (task
design-system/01) records the extended allow-list and adds the check to the gate.

## Decision

- **Permissive, allowed for any npm dependency:** MIT, ISC, Apache-2.0, BSD-2-Clause, BSD-3-Clause,
  0BSD, BlueOak-1.0.0, CC0-1.0. An SPDX expression passes when it is satisfied by these (`A OR B` needs
  one, `A AND B` both).
- **Named exceptions**, each with its licence, whether it is allowed only in development, and a reason
  (`web/src/test/licences.ts`, `EXCEPTIONS`): `@fontsource-variable/inter` (OFL-1.1, shipped: a font,
  an asset; its licence is served at `/licences/inter.txt`, kept identical to the package's by the
  test); `axe-core`, `@axe-core/playwright`, `lightningcss` and its platform binaries (MPL-2.0,
  development only, used unmodified); `argparse` (Python-2.0, development only); `caniuse-lite`
  (CC-BY-4.0, data, development only).
- **The check** is `web/src/test/licences.test.ts`, part of `make test-web` and so of the gate: every
  package in `web/package-lock.json` must declare a licence and be permissive or covered by its
  exception; an exception fails when the package's licence changes, and a development-only exception
  fails when the package becomes part of what ships (not `dev` in the lockfile). Adding a package
  under any other licence means adding an exception with its reason, reviewed with the change.
- Copyleft licences that would bind the app (GPL, AGPL, LGPL, SSPL, EUPL) and source-available ones
  have no place on the list.

## Alternatives turned down

- `license-checker` or `license-checker-rseidelsohn`: another dependency (with its own tree) for what
  the lockfile already records per package; the lockfile is what `npm ci` installs.
- Keeping the original three licences and excepting every other package one by one: ISC, BSD-2-Clause
  and 0BSD are as permissive as MIT, and the list of exceptions would hide the ones that matter.
- An exception per licence rather than per package: a new MPL or CC-BY package would pass unseen.
