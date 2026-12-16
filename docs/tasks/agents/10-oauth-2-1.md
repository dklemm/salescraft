---
title: OAuth 2.1
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oauth/, server/internal/app/, server/migrations/, server/internal/store/, web/src/features/connect/, web/src/app/, web/src/i18n/locales/, api/, web/e2e/, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, web/src/api/generated/, server/internal/command/policy.go, server/internal/mcp/, server/internal/secret/, server/internal/agent/, server/internal/auth/, server/internal/capture/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/09, design-system/10] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/oauth/flow_test.go, server/internal/oauth/cimd_test.go, server/internal/oauth/fuzz_test.go, web/src/features/connect/Connect.test.tsx, web/e2e/oauth.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T16:34:24.712Z'
base: 4de6b75410076cca3140e200df11decd72ab6453
built: '2026-12-16T17:21:52.531Z'
built-tree: 91f35caf1dcb95f7f43438d18ac0edf425f47cec
units: [api-contract, server-agents, server-core, server-store, web, web-agents, web-e2e, web-i18n]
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

- Server: package `server/internal/oauth` (metadata, CIMD fetcher, DCR, authorize, token, revoke, the
  consent commands and queries), migration 29 (five tenant tables with RLS and isolation fixtures),
  `app/oauth.go` (queries `oauth_requests.get`, `oauth_grants.list`; the agents' shared `crm_` bearer),
  `/mcp`'s `WWW-Authenticate` challenge. Decisions: "OAuth tokens are opaque, hashed, in one table, valid
  only at /mcp, on the agents' shared bearer"; "Client ID Metadata Documents are fetched with the address
  checked at connect time and cached in memory".
- Web: `features/connect` (the consent page, R-5.1.22), the `connect` catalogue in 12 locales,
  `app/returnTo.ts` (back to /connect after sign-in).
- Assumptions reported for docs/assumptions/agents.md, in order #a74 to #a86 (the SPEC markers use these
  numbers): scopes, resource and token audience, redirect URIs, untrusted authorize errors, revocation,
  rate limits, client names, the new agent's lines and name, the path-suffixed metadata URL, OAuth error
  format, the return after sign-in, CIMD cache and unused clients, the consent page in the shell.
