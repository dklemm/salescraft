---
title: 'Split the web bundle by route so no chunk passes Vite''s 500 kB warning'
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/app/, web/vite.config.ts, web/src/features/, web/src/ui/, web/e2e/, web/package.json, web/package-lock.json, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/12] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/app/bundle.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T11:56:50.528Z'
base: b650c4c826c3913b6a9e3a8ff455a37820620df3
built: '2026-12-15T12:17:53.860Z'
built-tree: 1aabda88f340f04ca852da89d4b978142fe8e5c5
units: [web, web-crm, web-ui]
blocked-by:
---

## Brief

`vite build` (lint-web, the gate) warns that the one app chunk is 663 kB minified (180 kB gzip): "Some
chunks are larger than 500 kB". Every warning is ours to fix (CLAUDE.md). Load each feature's screens
lazily (React.lazy / dynamic import per route in features/*/routes.tsx, with the router showing the
design system's skeleton while a chunk loads, and a chunk that fails to load handled like a failed
request), keep the shell, sign-in and i18n setup in the entry, and split large vendor libraries
(dnd-kit, cmdk) where they are only used by some screens. Do not raise chunkSizeWarningLimit. Test: a
build-output check (bundle.test.ts or a script the gate runs) that fails when any chunk passes 500 kB;
the e2e journeys still pass (`make e2e`).

## Tests

- `web/src/app/bundle.test.ts` (acceptance): builds the app and fails on a chunk over 500 kB, on any
  build warning, on a page or @dnd-kit / react-markdown loaded with the entry, and on the shell, sign-in
  or i18n setup missing from it. Fails on the old configuration (one 531 kB entry once pages were lazy;
  703 kB before).
- `web/src/app/lazy.test.tsx`: placeholders while a page's chunk loads, the page once loaded, one
  download; a chunk that fails shows the network error, sends no report, and loads on the next visit.
- `web/src/ui/ErrorBoundary.test.tsx`: a failed request reaching the boundary is shown and reported as
  a failed request is.
- `make e2e`: 157 journeys passed.

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

- Pages load through `lazyPage` (web/src/app/lazy.tsx) in each feature's routes.tsx; App wraps the page
  in Suspense with `PageLoading` inside its error boundary. The router counts navigations (`visit`), so a
  failed chunk is retried on the next one. Decision:
  docs/decisions/2026-12-15-web-pages-load-lazily-through-a-small-lazypage-helper-locale.md.
- vite.config.ts: one chunk per locale's catalogues, and `dnd` and `markdown` groups (after `react`) so
  the entry no longer loads drag and drop or Markdown. Largest chunk now `react` at 218 kB; the entry
  77 kB.
- Assumption (design-system.md#a74): a page chunk that fails to load shows the network error, is not
  reported, and is retried on the next navigation.

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
