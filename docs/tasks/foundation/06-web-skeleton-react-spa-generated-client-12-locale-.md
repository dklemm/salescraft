---
title: 'Web skeleton: React SPA, generated client, 12-locale i18n, auth screens, members page, workspace shell, embedded in crmd'
proposal: docs/proposals/foundation.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/, server/, api/, Makefile, .github/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/05]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: ["5.1", "5.2", "4.2"]  # the docs/SPEC.md section(s)
acceptance: [web/src/i18n/catalogues.test.ts, web/src/features/auth/Login.test.tsx, web/src/features/members/Members.test.tsx, server/internal/webui/webui_test.go]  # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 6 of the foundation proposal: the web app skeleton (spec §5.1, §5.2, §4.2).

- `web/`: Vite + React + TypeScript `strict` (plus `noUncheckedIndexedAccess`), ESLint
  strict-type-checked + react-hooks + jsx-a11y, Prettier, Vitest + Testing Library with coverage
  thresholds (80 % lines), `npm ci` with `ignore-scripts=true` in `web/.npmrc`, lockfile committed.
- Generated client: openapi-typescript + openapi-fetch from `api/openapi.yaml` into
  `web/src/api/generated/` via `make gen`; `lint-web` fails when stale. TanStack Query for data.
- i18n: i18next + ICU, catalogues `web/src/i18n/locales/<locale>/*.json` for en-US, en-GB, de-CH, de-DE,
  fr, es, it, sv, fi, nb, nl, da, each written for its market per CLAUDE.md (formal German and French,
  de-CH without ß); locale from the user's setting, then the browser; dates and numbers through `Intl`.
- Screens: login; accept invite (name and password); request and confirm password reset; workspace shell
  (top bar with workspace name, a business-line switcher listing the lines the user may see, user menu
  with locale switch and logout); members page (owners/admins: members with role and line access, invite
  with a role and line picker "all lines" or chosen lines, change role/access, revoke invites). Radix
  primitives; keyboard accessible; works at phone width.
- `server/internal/webui`: embeds `web/dist` (built by `make build-web`) and serves it with SPA fallback,
  cache headers and a strict CSP.
- Makefile: `lint-web` (tsc, eslint, generated client current), `test-web` (vitest coverage), `vuln-web`
  (`npm audit --omit=dev --audit-level=high`), `dup` (jscpd over server and web, `.jscpd.json`), all in
  `check`.

Read first: CLAUDE.md (rules), docs/SPEC.md §4 (architecture), docs/proposals/foundation.md (§3 design,
§5 tests), .agents/review-context.md ("architecture", "tests"). Tool versions from mise.toml. Docker is the
host's rootless daemon (see .agents/ENVIRONMENT.md): if test containers' ports are unreachable from the
sandbox, record it in ENVIRONMENT.md "Gotchas" and add a `make test-server-docker` runner as described
in /discipline:stack's go-react-postgres example. Check every new dependency (maintained, licence not
AGPL/SSPL/BUSL) and pin it. Keep `make check` green; never weaken lint.

## Tests

- `catalogues.test.ts`: every locale has the same keys as en-US and the same ICU placeholders; no value
  in a non-English catalogue equals the English one unless allow-listed (brand names).
- `Login.test.tsx`: success, wrong password, rate-limited messages; no console errors.
- `Members.test.tsx`: admins invite with all lines or chosen lines; members don't see admin actions.
- `webui_test.go`: index served for unknown paths; hashed assets get long cache headers; CSP set.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
