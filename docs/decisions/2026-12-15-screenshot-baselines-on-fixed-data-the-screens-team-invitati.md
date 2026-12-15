---
title: 'Screenshot baselines on fixed data: the screens'' team, invitations and lines answered by the test, the clock fixed'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [quality, ux]          # one or two of the spec's areas, e.g. invoicing
spec: ['§4.6', '§6']         # the docs/SPEC.md section(s)
tests: [web/e2e/visual.spec.ts, web/e2e/a11y.spec.ts] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/12       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Step 12 of docs/proposals/design-system.md (§3.9) asks for screenshot baselines of the key screens in
light and dark, "reduced motion, a fixed clock, a small pixel tolerance". The suite runs every spec
in parallel against one workspace (single-workspace mode, decision
docs/decisions/2026-12-15-browser-end-to-end-harness-playwright-runner-on-the-compose-.md), and the
journeys add members, invitations and business lines to it while the screenshots are taken, so the
Members page, Home's getting-started step and the palette's line commands differ from run to run.

## Decision

- `web/e2e/visual.spec.ts` runs against the real image and crmd, signed in as the owner, but
  answers `GET /v1/members` (the owner's own row from crmd, plus two fixed people),
  `GET /v1/invites` (one fixed invitation) and `GET /v1/business-lines` (two fixed lines) itself
  with `page.route`, and fixes the clock with `page.clock.setFixedTime(2026-06-01T09:00Z)`, so the
  invitation's expiry date is the same in every run.
- Pictures: sign-in, Home, Members, the invite dialog, the member drawer and the palette, light and
  dark, 1280 × 800; sign-in and Members at 390 × 844 in both themes. Chromium only. Before each
  picture the pointer leaves the page and `document.fonts.ready` is awaited. The tolerance is the
  config's `maxDiffPixelRatio: 0.01`, animations off, caret hidden.
- Baselines live under `web/e2e/__screenshots__/chromium/visual.spec.ts/`, written by
  `make e2e-update` in the runner image.
- axe (`web/e2e/a11y.spec.ts`) runs on the real data instead: it checks structure and contrast, which
  do not depend on which rows are there.

## Alternatives turned down

- **Masking the changing regions** (`mask:` on the tables): the tables are most of the Members page;
  masked, the picture no longer shows the table's look, which is what a visual smoke is for.
- **Running the visual spec alone, before the journeys** (a project dependency): the setup project
  already orders the run; one more serial stage slows every run and still leaves the owner's
  workspace to whatever an earlier run of `E2E_KEEP=1` left there.
- **A second workspace for the pictures**: the stack runs in single-workspace mode, as self-hosting
  does; a second workspace needs multi-workspace mode and a different origin per workspace.
- **Seeding fixed people through the API**: invitations must be accepted through Mailpit and every
  run's journeys still add rows beside them.

## Conventions taken during the build

- The fixed people are Ada Lovelace (admin, all lines) and Grace Hopper (member, one line); the
  invitation is to new.hire@example.com (RFC 2606 domain).
- The member drawer is pictured for Grace Hopper, the invite dialog with "Only selected business
  lines" chosen, so the lines' checkboxes show.
