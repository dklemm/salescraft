---
title: 'Lists UI and "Log touch" (lists, person and organisation pages, lead drawer), 12 locales, Playwright journey'
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/lists/, web/src/features/contacts/, web/src/features/leads/, web/src/app/, web/src/api/, web/src/i18n/locales/, web/e2e/, scripts/smoke.sh, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, web/src/ui/, web/src/features/import/, server/internal/prospect/touch.go, server/internal/prospect/registered_test.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/10, inbound/11, crm-core/12] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/lists/Lists.test.tsx, web/src/features/lists/LogTouch.test.tsx, web/e2e/lists.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T02:09:52.024Z'
base: b576fa7bc2068e7a953536dfe2dbfd0488317a9c
built: '2026-12-16T02:50:56.120Z'
built-tree: 76fe52b7f44006e23a1fd17921086dec43d68c43
units: [infra, web, web-crm, web-e2e, web-i18n, web-inbound, web-ui]
blocked-by:
---

## Brief

Step 12 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

Lists UI and "Log touch" (lists, person and organisation pages, lead drawer), 12 locales, Playwright journey; smoke steps for capture and ingest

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
- The People and Organisations headers link to the import wizard (/import, built by inbound/10),
  for members who may import; left from inbound/10, which did not own web/src/features/contacts/.

## Tests

- `web/src/features/lists/Lists.test.tsx`
- `web/src/features/lists/LogTouch.test.tsx`
- `e2e/lists.spec.ts`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `/lists` and `/lists/<id>` (`web/src/features/lists/`), "Log touch" on a list's rows, the person and
  organisation pages and the lead drawer; "Import a CSV" in the People and Organisations headers; Lists
  in the navigation after Organisations, `g i`. Spec: R-5.1.21 (new), R-5.1.2, R-5.1.5, R-5.1.10,
  R-5.1.18, §4.6 smoke. Catalogue `lists.json` in the 12 locales, `shell.json` nav and import keys.
- Smoke (`scripts/smoke.sh`): a capture token captures a lead with its bearer; a product's ingest key
  signs an event (a wrong signature is `401`); both leads are found in `GET /v1/leads`.
- Decision: docs/decisions/2026-12-16-the-list-page-reads-its-list-from-get-v1-prospect-lists-and-.md
  (no query of one list; bulk commands in batches of 500).
- Assumptions (marked in the spec, listed in the builder's report for docs/assumptions/inbound.md):
  the nav place and letter; the touch dialog's line from a page; no time and no outreach override in
  the touch dialog; no saved-filter source for adding members; archive without asking and no list
  editing yet; bulk choice over the members shown; the lead drawer's touch target; the import link for
  every member.
