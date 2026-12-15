---
title: 'Chart colours as classes from existing tokens, not --chart-* custom properties'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [reports]              # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.17, R-5.1.6]    # the docs/SPEC.md section(s)
tests: [web/src/ui/charts/colours.test.ts, web/src/ui/theme/tokens.test.ts] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: reports/05             # where it came from: docs/proposals/reports.md §3.5, task reports/05
---

## Trigger

Task reports/05 (docs/proposals/reports.md §3.5) asks for chart colours as tokens `--chart-1…4` in
`web/src/ui/charts/charts.css`, built with `light-dark()` from the accent and greys. R-5.1.6 and
`web/src/ui/theme/tokens.test.ts` let a stylesheet read only the custom properties `tokens.css`
declares, so a `--chart-1` declared anywhere else fails the gate wherever it is read; `tokens.css` is
outside the task's paths.

## Decision

The four chart colours are the classes `.chart1` … `.chart4` in
`web/src/ui/charts/charts.module.css`, each setting `color` to existing tokens
(`var(--accent-9)`, `light-dark(var(--accent-12), var(--accent-11))`,
`light-dark(var(--gray-10), var(--gray-9))`, `light-dark(var(--amber-11), var(--amber-9))`). A
series' fill, outline and hatch stripes read it as `currentColor`; the hatch patterns carry the class
on their `<pattern>`, so their stripes inherit it. No colour literal leaves `tokens.css`, and every
stylesheet still reads only declared tokens. `colours.test.ts` reads the classes from the stylesheet,
resolves them through `tokens.css` in both themes and requires at least 3:1 against `--bg`,
`--bg-subtle`, `--bg-raised` and the outlined fill `--bg-hover`.

## Alternatives turned down

- `--chart-1…4` declared in `tokens.css` (with the contrast pairs in `contrast.test.ts`): the
  natural home, but outside this task's paths; worth doing if other screens need chart colours, and
  then the classes become `color: var(--chart-N)`.
- `--chart-*` declared in a stylesheet of the charts: fails R-5.1.6's "reads only declared tokens".
- Colours as SVG presentation attributes (`fill="var(--chart-1)"`) set from TypeScript: hides the
  reads from the token check rather than satisfying it.

## Tried and abandoned

- `--bg-active` as the outlined series' pale fill: the dark accent (`#5f5cf0`) is 2.96:1 on it, under
  WCAG 1.4.11's 3:1; `--bg-hover` passes.
