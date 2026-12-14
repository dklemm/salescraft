---
title: 'Web app tooling: TypeScript 5.9, ESLint 10 with a jsx-a11y peer override, jscpd 5 pinned, a small router, a fake fetch in component tests'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ['4.2', '5.1', '5.2']  # the docs/SPEC.md section(s)
tests: [web/src/i18n/catalogues.test.ts, web/src/features/auth/Login.test.tsx, web/src/features/members/Members.test.tsx, web/src/app/App.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/06          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/06 (web skeleton) names the stack (§4.2: React, Vite, strict TypeScript, openapi-typescript
and openapi-fetch, TanStack Query, i18next with ICU, Radix) and the gate (ESLint strict-type-checked,
react-hooks, jsx-a11y, Prettier, Vitest with coverage, npm audit, jscpd) but not the versions, how
pages are routed, or how component tests stand in for the server.

## Decision

- **Versions, all pinned exactly** (`save-exact`, lockfile committed, `ignore-scripts=true` in
  `web/.npmrc`; every dependency MIT, Apache-2.0 or BSD-3-Clause): React 19.3, Vite 8.4, Vitest 5.1,
  TanStack Query 5, openapi-fetch 0.17 and openapi-typescript 7.13, i18next 27 with react-i18next 18,
  i18next-icu 2.7 and intl-messageformat 12, `@radix-ui/react-dropdown-menu` 2.2, fast-check 4.
- **TypeScript 5.9**, not 6 or 7: typescript-eslint 8.76 supports `<6.1` and openapi-typescript 7.13
  `^5`. `strict` plus `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`,
  `noPropertyAccessFromIndexSignature` and the unused checks.
- **ESLint 10** with typescript-eslint's `strictTypeChecked` and `stylisticTypeChecked`, react-hooks'
  `recommended-latest`, jsx-a11y's `strict`. jsx-a11y (last release 6.10.2, 2024-10) declares ESLint
  up to 9; an npm `overrides` entry lets it take ESLint 10 (it uses none of the APIs 10 removed, and
  its rules run in the gate). ESLint 9 is out of support. The config file itself is linted without
  type information (typescript-eslint's `disableTypeChecked`: it is JavaScript outside the TS project
  and its plugins ship no types).
- **jscpd 5** as a pinned dev dependency run from `web/` over `web/src` and `server/` with
  `web/.jscpd.json` (code formats only; translation catalogues are left out, since en-GB and de-CH
  repeat en-US and de-DE on purpose and catalogues.test.ts guards them; threshold 2 %), instead of
  `npx --yes jscpd@4`, which would fetch an unpinned package at every run.
- **A small router** (`web/src/app/router.tsx`: the path, `navigate`, `Link`, `Navigate`, and reading a
  link's `#token=` once and dropping it from the address bar) for the handful of flat routes.
- **Component tests answer from a fake fetch** (`web/src/test/fakeApi.ts`) handed to openapi-fetch:
  a table of routes and the documented answers, every request recorded. The server's behaviour is
  tested against Postgres in `server/`.
- **Every catalogue is bundled** (`import.meta.glob`, eager); the build splits React, the i18n libraries
  and the other libraries into chunks of their own, so none passes Vite's 500 kB warning.
- **Every console error or warning fails a test** (`web/src/test/setup.ts`), the web side of "tests fail
  on error logs they did not expect".

## Alternatives turned down

- React Router or TanStack Router: a dependency for six flat routes; worth taking when the CRM core
  adds nested, parameterised routes (detail pages), and the router is one file to replace.
- MSW for API mocking: another dependency and a service-worker or interceptor layer, where
  openapi-fetch already takes a `fetch`.
- Lazy-loaded catalogues per locale: less to download, but an async start and a flash of the wrong
  language; the twelve catalogues are a few kB each.
- TypeScript 7 (the native compiler): typescript-eslint and openapi-typescript do not support it yet.

## Tried and abandoned

- ESLint 9 with jsx-a11y's declared peer range: installs cleanly, but npm marks every 9.x deprecated
  ("no longer supported"), so the gate would run on an unmaintained linter.

## Conventions taken during the build

- Prettier: print width 110, single quotes, trailing commas.
- Coverage thresholds: 80 % of lines and statements over `web/src` (generated client, tests and
  `main.tsx` left out).
