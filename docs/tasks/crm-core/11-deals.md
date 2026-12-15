---
title: Deals
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/deals/, web/src/features/records/, web/src/features/contacts/, web/src/i18n/locales/, docs/SPEC.md, web/src/features/shell/, web/src/app/, web/src/i18n/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/10]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [R-5.1.13, R-5.1.14]   # the docs/SPEC.md section(s)
acceptance: [web/src/features/deals/Board.test.tsx, web/src/features/deals/DealDetail.test.tsx, web/src/features/deals/motionValue.property.test.ts, web/src/features/deals/LostDialog.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T08:36:24.986Z'
base: eec11ef1b2d5cd47437b55ce545698d55370f633
built: '2026-12-15T09:05:47.543Z'
built-tree: 470ce603dc613db279a594191b1a530c89dc28d2
units: [web, web-crm, web-i18n]
blocked-by:
---

## Brief

Step 11 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1–1.5 days:

Deals: the board (drag between stages and within columns by mouse and keyboard, optimistic `deal.move` with `If-Match` and rollback on conflict, won/lost drop zones, totals, flags, filters, list view); the deal page (stage bar, motion form with live value, people and roles, won/lost/reopen, timeline)

The design is in docs/proposals/crm-core.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/crm-core.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/crm-core.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/crm-core.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/features/deals/Board.test.tsx`
- `web/src/features/deals/DealDetail.test.tsx`
- `web/src/features/deals/motionValue.property.test.ts`
- `web/src/features/deals/LostDialog.test.tsx`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Spec: R-5.1.13 (board and list) and R-5.1.14 (deal page); Deals added to the shell's navigation and
  palette tests (the entry was already in `nav.ts`, shown once the route exists).
- Texts: a new `deals` namespace in all twelve locales (decision
  docs/decisions/2026-12-15-deal-texts-live-in-a-deals-catalogue-namespace.md); a few words that are the
  same as English in that language (Status, Person, Pipeline, Board, Details, Filters) are allow-listed
  in `web/src/i18n/catalogues.test.ts` with the reason.
- The live value mirrors `server/internal/deal/value.go` in BigInt (half even), pinned by the server's
  golden cases and properties in `motionValue.property.test.ts`.
- Assumptions reported to the workflow: list defaults to open deals; board filters are owner and tags only
  (no custom-field filter in the board query); conflict notice on a refused move; stage-bar moves go to
  the top; currency change keeps amounts; new-deal defaults; Won/Lost in the card menu; 100 cards per
  "Show more"; tags filter needs all tags.
