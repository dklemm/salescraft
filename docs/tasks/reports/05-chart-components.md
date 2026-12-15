---
title: Chart components
proposal: docs/proposals/reports.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/charts/, docs/SPEC.md, web/src/features/shell/, web/src/app/, web/src/i18n/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/05] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/charts/scale.test.ts, web/src/ui/charts/charts.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T15:32:26.172Z'
base: 67ad2a64013d2b5d2bc24604072a566d5158e2bd
built: '2026-12-15T15:51:16.432Z'
built-tree: 100149923149a6dd72597ba92a650b2b8bf36ecd
units: [web-i18n, web-ui]
blocked-by:
---

## Brief

Step 5 of the `reports` proposal (docs/proposals/reports.md §6), estimated 1 day:

Chart components: `scale`, `BarList`, `ColumnChart`, `StatTile`, `ChartFrame` with the table alternative, tooltips, hatch patterns, `--chart-*` tokens in both themes

The design is in docs/proposals/reports.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/reports.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/reports.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/reports.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/ui/charts/scale.test.ts`
- `web/src/ui/charts/charts.test.tsx`

Plus the tests docs/proposals/reports.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `web/src/ui/charts/`: `scale.ts` (nice ticks, linear scale, bands, stacks; pure), `series.ts`
  (data and series types), `marks.tsx` (hatch patterns, marks, swatches), `behaviour.tsx` (measured
  width, roving focus, accessible names, compact ticks, Radix tooltips), `BarList`, `ColumnChart`
  (with the pure `columnGeometry`), `StatTile`, `ChartFrame` (+ `datumTable`), `charts.module.css`,
  `index.ts`. Messages `ui.charts.*` in the 12 `common.json` catalogues.
- Tests: `scale.test.ts` (fast-check: ticks, scale, bands, stacks, no column outside the plot; a
  regression for a denormal maximum that looped forever), `charts.test.tsx` (tables, names, legend,
  roving keys, tooltip on focus and hover, Escape, selection, measured width, compact ticks, label
  thinning, tiles), `colours.test.ts` (each chart colour at least 3:1 on the surfaces, both themes).
- SPEC R-5.1.17. Decision "Chart colours as classes from existing tokens, not --chart-* custom
  properties" (the proposal's `--chart-*` tokens would have to live in `tokens.css`, outside this task).
- Conventions: tooltips anchored to a wrapper around the focusable bar so they don't describe it a
  second time; hover delay 150 ms; outlined fill `--bg-hover`; StatTile's "{numerator} of {denominator}".
- Assumptions (docs/assumptions/reports.md): a11 the chart is a group named by the caption, not
  `role="img"`; a12 one tab stop per chart, arrow keys between bars; a13 the chart colours.
