---
title: Outreach enforcement
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/outreach/, server/internal/command/, server/internal/activity/, server/internal/prospect/, server/internal/contact/, server/internal/httpapi/, server/migrations/, server/internal/store/, api/, docs/SPEC.md, web/src/api/generated/, server/internal/app/, server/internal/demo/, web/e2e/lists.spec.ts] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/03, agents/04, inbound/11] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/outreach/enforce_test.go, server/internal/outreach/draft_test.go, server/internal/httpapi/problem_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T10:28:27.492Z'
base: 31076f2d4f8f111def9caf3e0adc60ca52700ae9
built: '2026-12-16T11:08:37.519Z'
built-tree: 1fedbd806af15e7e8fbabb6df2c7c5025e067f71
units: [api-contract, server-agents, server-core, server-crm, server-inbound, server-store, web, web-e2e]
blocked-by:
---

## Brief

Step 5 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

Outreach enforcement: `OutreachScoped` on the outreach commands of `crm-core`/`inbound`, the `Outreach` TxCheck, override, `outreach_denied` problem and MCP fields, eligibility in person/org/list outputs, drafts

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
- Note from agents/04: package outreach imports contact (bases, statuses, attribution, not-found
  errors), so eligibility in the person and organisation outputs is added outside contact (in app), or
  those types move; contact must not import outreach.

## Tests

- `server/internal/outreach/enforce_test.go`
- `server/internal/outreach/draft_test.go`
- `server/internal/httpapi/problem_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- The `Outreach` TxCheck is `outreach.Enforcer.Check`, on `app.NewLayer` (so crmd's REST and, later, MCP);
  it share-locks each target before deciding. Refusals are `command.OutreachRefusal` (403
  `outreach_denied` with `command.OutreachDenied`), rendered by httpapi as `OutreachProblem`
  (docs/decisions/2026-12-16-outreach-refusals-carry-the-denied-outreach-as-a-typed-field.md).
- Drafts: package outreach (`outreach_draft.create/discard/mark_sent`, `outreach_drafts.list`, migration
  27), touch logged through `prospect.LogTouchIn`; eligibility embedded by app wrappers
  (docs/decisions/2026-12-16-outreach-drafts-live-in-package-outreach-which-imports-prosp.md).
- Assumptions built (listed by the workflow in docs/assumptions/agents.md): `activity.create` is no
  outreach command; `outreach_draft.mark_sent` names the draft's line, channel and contact (409
  `outreach_draft_mismatch`); the drafts' fields, limits and who may discard or mark sent; a
  multi-target command refused as a whole naming the first denied target; the problem's fields; where
  eligibility is embedded and how.
- Not inside this task's paths: `web/e2e/lists.spec.ts` adds a cold person with a `.com` address to an
  email list and logs an email touch, which the rules now deny (unverified-cold-email), so `make e2e`
  fails on it until the journey gives the person and organisation a warm basis (or the web app's
  override dialog, agents/12, exists).
