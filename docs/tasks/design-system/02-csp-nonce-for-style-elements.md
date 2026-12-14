---
title: CSP nonce for style elements
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/webui/, server/internal/httpapi/, api/, web/src/api/, web/src/app/, web/src/main.tsx, web/index.html, web/package.json, web/package-lock.json, scripts/smoke.sh, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/01] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/webui/webui_test.go, server/internal/webui/nonce_test.go, server/internal/httpapi/clienterrors_test.go, web/src/app/csp.test.ts, web/src/api/report.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T23:22:45.755Z'
base: e90b88ff9e82dbefb51cd7f5240b21778a782dc6
built: '2026-12-14T23:31:09.271Z'
built-tree: 9504556215c26bea60e39e1eadb39e922c096bc9
units: [api-contract, dependencies, infra, server-core, web]
blocked-by:
---

## Brief

Step 2 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 0.5–1 day:

CSP nonce for style elements: crmd fills a fresh nonce into the index's meta and the CSP header, index `no-store`; `app/csp.ts` sets it through `get-nonce`; report kind `csp` (server, OpenAPI, client, listener); smoke checks; spec R-4.2.2, R-4.2.3, §5.3 and a decision

The design is in docs/proposals/design-system.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/design-system.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/design-system.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/design-system.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/webui/webui_test.go`
- `server/internal/webui/nonce_test.go`
- `server/internal/httpapi/clienterrors_test.go`
- `web/src/app/csp.test.ts`
- `web/src/api/report.test.ts`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Built as docs/proposals/design-system.md §3.4–§3.5; recorded in
  docs/decisions/2026-12-14-a-per-response-csp-nonce-for-style-elements.md (Vite's `html.cspNonce`,
  `'unsafe-inline'`, a style hash and `report-uri` turned down). Spec: R-4.2.2, R-4.2.3, §5.3.
- Conventions taken without asking (technical, invisible to users): an unusable build (placeholder
  missing or twice) answers `503` with its own message naming the placeholder rather than the
  "not built" one; the index answer ignores conditional and range headers and sets `Content-Length`;
  `csp.ts` accepts only a value shaped as a CSP nonce, so the literal placeholder of Vite's dev server
  sets nothing; a blocked URL without an origin is reported as its scheme (`data:`), and a value that
  is neither a URL nor a browser keyword as `unknown`; violations are listened for on `document` in
  `App`, beside the other error listeners.
- Builds on none of the open answers A1–A12 of docs/assumptions/design-system.md, so the spec text
  carries no assumption markers.

