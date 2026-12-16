---
title: Agents and API tokens
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/agent/, server/internal/httpapi/, server/internal/app/, server/migrations/, server/internal/store/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/command/policy.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/01]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/agent/agent_test.go, server/internal/agent/token_test.go, server/internal/httpapi/bearer_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T05:57:42.324Z'
base: 1ac74099829879416210945571712283cc0abc18
built: '2026-12-16T06:23:33.636Z'
built-tree: f41514b6a90809f54c1d7caca8f1022fe613ca8b
units: [api-contract, server-agents, server-core, server-store, web]
blocked-by:
---

## Brief

Step 2 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

Agents and API tokens: tables, `agent.*` and `agent_token.*` commands, bearer authenticator, per-agent rate limits, agent queries, REST mount; spec §2, §4.5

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

- `server/internal/agent/agent_test.go`
- `server/internal/agent/token_test.go`
- `server/internal/httpapi/bearer_test.go`
- `server/internal/store/isolation_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Tables `agents`, `agent_lines`, `agent_policies`, `agent_tokens` (migration 23), each with isolation
  fixtures; package `server/internal/agent` (commands `agent.create/update/deactivate/reactivate/set_policy`,
  `agent_token.create/revoke`; queries `agents.list`, `agents.get` with the policy grid,
  `agent_tokens.list`); spec R-3.13.3 to R-3.13.6, §2, §4.4, §4.5, §5.3, R-3.9.2.
- Agent tokens are a table of their own on the one bearer authenticator
  (docs/decisions/2026-12-16-agent-api-tokens-in-a-table-of-their-own-on-the-one-bearer-a.md).
- The REST adapter applies the autonomy policy to agents' commands (`app.autonomyRunner`) and queries
  (`httpapi.serveQuery` → `command.QueryPolicy`) until agents/03 puts it in the layer's chain
  (docs/decisions/2026-12-16-agents-autonomy-policy-applied-by-the-rest-adapter-until-the.md).
- `oauth_grants.list` and `oauth_grant.revoke` are left to agents/10, which creates the grants table.
- Assumptions (proposed numbers, as the spec marks them): a19 scopes (`crm:read` always, `crm:write`
  besides), a20 rates and code (bursts 30/100, `429 too_many_attempts`), a21 `tokenHint` (last 4) instead
  of an 8-character prefix, a22 a deactivated agent gets no new token (`409 agent_deactivated`) and
  reactivation restores its live tokens, a23 description up to 1,000 characters.
