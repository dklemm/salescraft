---
title: 'Split the web bundle by route so no chunk passes Vite''s 500 kB warning'
proposal: docs/proposals/design-system.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/app/, web/vite.config.ts, web/src/features/, web/src/ui/, web/e2e/, web/package.json, web/package-lock.json, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/12] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/app/bundle.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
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

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
