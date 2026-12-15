---
title: 'Line colours: twelve line-colour tokens with contrast checks, shown in the line switcher, settings and line badges'
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/theme/, web/src/ui/base/, web/src/features/shell/, web/src/features/settings/, web/src/features/records/, web/src/i18n/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/09]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/theme/contrast.test.ts, web/src/ui/theme/tokens.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T08:20:56.826Z'
base: 826578538ab28e2875a70de05c6d6dc72d9595e2
built: '2026-12-15T08:28:54.595Z'
built-tree: d7b2fc4c44cfc71ef6c02993d9bf855a871388d1
units: [web, web-crm, web-ui]
blocked-by:
---

## Brief

Follow-up to crm-core/09 (its builder could not reach the design tokens). R-3.2.1 gives each business line
one of twelve named colours (indigo, blue, cyan, teal, green, lime, amber, orange, tomato, pink, violet,
brown; docs/assumptions/crm-core.md#a26). Add a token per colour to web/src/ui/theme/tokens.css for light
and dark (a solid swatch and a subtle background with readable text), extend the contrast test so each
pair passes WCAG AA, and show the colour: a dot in the line switcher (shell), the colour picker in
settings (swatches with their names, not words only), and a small line badge component in ui/base that
crm-core's record screens use. Colour is never the only signal: the line's name stays beside it.
Follow decision "Visual direction: crisp and modern design system". Keep `make check` green.

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

Spec: R-5.1.12 (new), R-5.1.8 and R-5.1.9 updated. Tokens `--line-<colour>`, `--line-<colour>-subtle`,
`--line-<colour>-text` in `web/src/ui/theme/tokens.css`; the list of colours in
`web/src/ui/theme/lineColours.ts`, which settings' `LINE_COLOURS` reuses typed as the API's colour (the
compiler refuses the two drifting apart). `LineBadge` (ui/base) shows the dot beside the name, `badge`
(a pill) or `inline`; `LineName` (features/records) uses it, inline by default. Wired into the line
switcher, the business lines' colour column and colour picker, and the products' line column (pill).
The contacts screens get the dot through `LineName` without changes of their own (outside this task's
paths).

Tests: `contrast.test.ts` (each line's text at least 4.5:1 on its subtle background and the page, its
swatch at least 3:1 on the page, hover, pressed, highlighted and its subtle background, both themes),
`tokens.test.ts` (the 36 tokens, light and dark, nothing else under `--line-`, swatches kept apart),
`LineBadge.test.tsx`, `LineName.test.tsx`, and the switcher and settings tests.

Assumptions for people (reported to the workflow): the exact shades (Radix-like hues, light solids
darkened to reach 3:1); where a line is a pill rather than an inline dot; the switcher's button showing
the chosen line's dot.
