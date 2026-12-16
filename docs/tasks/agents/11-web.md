---
title: 'Web: agent settings, connect guide and approvals queue'
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/agents/, web/src/features/approvals/, web/src/features/today/, web/src/app/, web/src/i18n/locales/, web/e2e/, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, web/src/features/settings/Settings.tsx] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/10, crm-core/12] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/agents/Agents.test.tsx, web/src/features/approvals/Approvals.test.tsx, web/e2e/agents.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T18:05:10.305Z'
base: b06c13e4366c469540dc90829914bfbbbf7a6460
built: '2026-12-16T18:47:15.235Z'
built-tree: a4bdd9fffa1271a3eec55806369547722820a6e8
units: [web, web-agents, web-crm, web-e2e, web-i18n]
blocked-by:
---

## Brief

Step 11 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1.5 days:

Web: Settings → Agents (list, create, policy grid, tokens, connected clients, activity), Connect guide, Approvals queue with preview and keyboard triage, Today panels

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
- Left from agents/07: crm-core's audit-trail view reads the same history query agents use
  (analysis history, R-3.13.9), as the agents proposal says.

## Tests

- `web/src/features/agents/Agents.test.tsx`
- `web/src/features/approvals/Approvals.test.tsx`
- `e2e/agents.spec.ts`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
