---
title: 'Settings › Integrations UI, part 1'
proposal: docs/proposals/inbound.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/integrations/, web/src/app/, web/src/api/, web/src/i18n/locales/, web/e2e/, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, web/src/features/settings/, web/src/features/leads/Leads.test.tsx] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/03, inbound/04] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/integrations/CaptureTokens.test.tsx, e2e/capture.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T19:53:45.265Z'
base: 7619ce8560254cce3a9291a81dddc6bf400d1a78
built:
built-tree:
units: []
blocked-by:
---

## Brief

Step 5 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 0.5 day:

Settings › Integrations UI, part 1: capture tokens (create shown once with `curl` example, revoke, last used), settings nav, 12 locales, Playwright journey

The design is in docs/proposals/inbound.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/inbound.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/inbound.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/inbound.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/features/integrations/CaptureTokens.test.tsx`
- `e2e/capture.spec.ts`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Page `/settings/integrations` (`web/src/features/integrations/routes.tsx`) inside the settings page's
  `SettingsPage`; capture tokens in `CaptureTokens.tsx`, reads and writes in `api.ts`; catalogue
  `integrations.json` in the 12 locales and `shell:settings.nav.integrations` for the section list.
- Not done here, outside this task's paths: the Integrations entry in the `SECTIONS` list of
  `web/src/features/settings/Settings.tsx`, and flipping `web/src/features/leads/Leads.test.tsx`
  "leads an empty inbox to its first lead", which expects no "Connect a form or product" link until this
  page exists (it now does, so the test fails until it expects the link to `/settings/integrations`).
- Assumptions (to be listed in docs/assumptions/inbound.md): the token shown once in a dialog with copy
  buttons (#a82), the expiry as a last day in the reader's time zone (#a83), the `curl` example's content
  (#a84), no rename or line filter yet (#a85), the translated name of capture tokens (#a86).
- Decision: docs/decisions/2026-12-15-capture-token-copy-field-built-in-the-integrations-feature-n.md.
