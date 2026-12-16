---
title: OAuth 2.1
proposal: docs/proposals/agents.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oauth/, server/internal/app/, server/migrations/, server/internal/store/, web/src/features/connect/, web/src/app/, web/src/i18n/locales/, api/, web/e2e/, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, web/src/api/generated/, server/internal/command/policy.go, server/internal/mcp/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/09, design-system/10] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/oauth/flow_test.go, server/internal/oauth/cimd_test.go, server/internal/oauth/fuzz_test.go, web/src/features/connect/Connect.test.tsx, web/e2e/oauth.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T15:47:17.779Z'
base: f804b88346bb4320628ed555d1a79738e64078cf
built:
built-tree:
units: []
blocked-by:
---

## Brief

Step 10 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1–1.5 days:

OAuth 2.1: metadata endpoints, CIMD and DCR, authorize, consent page (`/connect`), token with PKCE and rotation, revoke, `WWW-Authenticate` on `/mcp`

The design is in docs/proposals/agents.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/agents.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/agents.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/agents.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/oauth/flow_test.go`
- `server/internal/oauth/cimd_test.go`
- `server/internal/oauth/fuzz_test.go`
- `web/src/features/connect/Connect.test.tsx`
- `e2e/oauth.spec.ts`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
