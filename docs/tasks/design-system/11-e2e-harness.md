---
title: E2E harness
proposal: docs/proposals/design-system.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [scripts/, deploy/, web/e2e/, web/package.json, web/package-lock.json, web/tsconfig.json, web/tsconfig.node.json, web/eslint.config.js, web/.jscpd.json, web/vite.config.ts, web/.gitignore, Makefile, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/02] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/e2e/harness.spec.ts, web/e2e/signin.spec.ts, scripts/deploy_test.sh] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Step 11 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 1 day:

E2E harness: `scripts/stack.sh` shared with `smoke.sh`, `scripts/e2e.sh`, `deploy/compose.e2e.yml`, Mailpit profile `e2e`, runner image (pinned Playwright, version check in `deploy_test.sh`), Playwright config (Chromium; Firefox and WebKit for `@cross`), fixtures (console, page errors, CSP, 5xx, crmd error log, Mailpit, API seeding, roles, axe), the harness spec and a first sign-in journey; `make e2e`, `make e2e-update`; Vitest and jscpd configs; a decision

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

- `web/e2e/harness.spec.ts`
- `web/e2e/signin.spec.ts`
- `scripts/deploy_test.sh`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
