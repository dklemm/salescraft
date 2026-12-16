---
title: 'Web: insights feed, outreach settings and eligibility'
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/insights/, web/src/features/outreach/, web/src/features/contacts/, web/src/features/lists/, web/src/app/, web/src/i18n/locales/, web/e2e/, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, web/src/ui/clipboard.ts, web/src/ui/clipboard.test.ts, web/src/features/settings/Settings.tsx, web/src/features/agents/Agents.test.tsx] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/11]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/insights/Insights.test.tsx, web/src/features/outreach/Outreach.test.tsx, web/e2e/outreach.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T19:31:38.062Z'
base: e604dc82515efa7ec883e0e848a9414fee2c921a
built: '2026-12-16T20:24:25.274Z'
built-tree: e67ba51e326fecf0164bcf55c57f514db16aefc7
units: [web, web-agents, web-crm, web-e2e, web-i18n, web-inbound]
blocked-by:
---

## Brief

Step 12 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

Web: Insights feed, Settings → Outreach, eligibility chips, override dialog, drafts on person and list pages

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

- `web/src/features/insights/Insights.test.tsx`
- `web/src/features/outreach/Outreach.test.tsx`
- `e2e/outreach.spec.ts`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Gate fix: "Add a rule" re-rendered the country picker's ~250 options on every keystroke (about 20 ms
  a key in jsdom), so its test timed out under the full suite's load. `CountrySelect`
  (web/src/features/contacts/ContactFields.tsx) is now memoised with its options, and the dialog passes
  it a stable `onChange`; regression test web/src/features/contacts/CountrySelect.test.tsx. A technical,
  invisible choice; no assumption.
