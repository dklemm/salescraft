---
title: Leads inbox UI
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/leads/, web/src/app/, web/src/api/, web/src/i18n/locales/, web/e2e/, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, web/src/features/contacts/People.test.tsx] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/02, crm-core/12] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/leads/Leads.test.tsx, web/src/features/leads/ConvertDialog.test.tsx, web/e2e/leads.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T17:40:20.368Z'
base: 3d5426790e77543263782bc139b9f3010a4c4ac7
built: '2026-12-15T18:24:13.406Z'
built-tree: 61123fd45208fd291705235b293ae63a198a1b05
units: [web, web-e2e, web-i18n, web-inbound]
blocked-by:
---

## Brief

Step 3 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

Leads inbox UI: list, tabs, filters, keyboard triage, drawer, convert dialog, quick add, empty state, nav badge, 12 locales, Playwright journey

The design is in docs/proposals/inbound.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/inbound.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/inbound.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/inbound.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/features/leads/Leads.test.tsx`
- `web/src/features/leads/ConvertDialog.test.tsx`
- `web/e2e/leads.spec.ts`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `web/src/features/leads/`: the page `/leads` (`LeadsPage.tsx`: tabs with counts, filters in the address,
  table with row menus, keyboard triage registered as palette commands), the drawer (`LeadDrawer.tsx`),
  the dialogs (`DisqualifyDialog`, `AssignDialog`, `ConvertDialog` on crm-core's `MotionForm`, `NewLead`),
  the reads and the optimistic moves (`api.ts`, `useLeadMove`/`patchList`), the triage helpers
  (`triage.ts`, property-tested). Decision:
  docs/decisions/2026-12-15-leads-inbox-triage-moves-patch-the-cached-lists-and-roll-bac.md.
- Shell: Leads in the navigation after Today (`g l`), with the new-leads badge (`NewLeadsBadge`,
  `LeadsGlyph`). Catalogue `leads.json` in the 12 locales and `nav.leads`/`nav.newLeads` in `shell.json`.
- e2e: `web/e2e/leads.spec.ts` (add, qualify by keyboard, convert, open the deal; `@cross`), Leads in the
  axe sweep, `/v1/leads/counts` answered empty for the screenshots (`app.ts`, `emptyWorkspace`).
- Spec: R-5.1.18 (new), R-5.1.2 and R-5.1.5 (Leads, `g l`).
- Assumptions built (reported to the workflow, spec-marked #a56–#a66): convert on `v`, not `c` (quick
  add's chords); quick add of a lead on the page only; no history in the drawer yet; the empty state's
  import and integrations links only once their pages exist; the badge; drawer actions close it, qualify
  and reopen without confirmation; the new-lead form; the "is now a deal" step; no delete/restore yet;
  Enter through focus; the address parameters.
