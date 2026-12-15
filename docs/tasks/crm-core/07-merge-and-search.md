---
title: Merge and search
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/migrations/, server/internal/contact/, server/internal/search/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/telemetry/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/06]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/contact/merge_test.go, server/internal/contact/merge_property_test.go, server/internal/search/search_test.go, server/internal/search/scope_property_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T03:43:09.119Z'
base: 5ee6b3634f82cef66dffe053e60a0156ceec5d22
built: '2026-12-15T04:07:23.929Z'
built-tree: 0afdfe40117a61ba107cced42878a03440775bcb
units: [api-contract, server-core, server-crm, server-store, web]
blocked-by:
---

## Brief

Step 7 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1 day:

Merge and search: `person.merge`, `organisation.merge` (every reference moved, custom refs rewritten, survivor rules); migration 00010 (`pg_trgm`); `GET /v1/search`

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

- `server/internal/contact/merge_test.go`
- `server/internal/contact/merge_property_test.go`
- `server/internal/search/search_test.go`
- `server/internal/search/scope_property_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `person.merge`, `organisation.merge` (server/internal/contact/merge*.go; docs/SPEC.md R-3.3.8):
  every reference moved in one transaction, person_ref/org_ref values rewritten (`app_rewrite_ref`,
  migration 11), survivor rules per docs/assumptions/crm-core.md#a5; restore of a merged record is
  `409 person_merged` / `organisation_merged`. Decision:
  docs/decisions/2026-12-15-merges-move-rows-in-place-under-column-level-grants-referenc.md.
- Migration 10 (`pg_trgm`, trigram indexes, `app_search_score`, `app_phone_digits`) and
  `GET /v1/search` (server/internal/search; docs/SPEC.md R-3.3.9). Decision:
  docs/decisions/2026-12-15-search-ranks-with-pg-trgm-word-similarity-and-one-sql-scorin.md.
- Tests: contact/merge_test.go, contact/merge_property_test.go (random graphs: no reference to a
  deleted record afterwards, rows conserved, do_not_contact kept), search/search_test.go,
  search/scope_property_test.go, search/term_test.go (fuzz + property of the term parser),
  app/search_test.go (REST, 422 at query.q).
- Assumptions made where the spec was silent (to be listed in docs/assumptions/crm-core.md): a merge
  that changes a record of a hidden line is 403 business_line_forbidden; the survivor keeps its fields,
  fills its blanks from the merged record, `fields` picks the merged record's per field (address as one
  block); deleted relationships move too, the combined one is deleted; record limits (20 emails/phones/
  domains) do not cut a merge, tags capped at 50; merged records cannot be restored; search hits carry
  name + main email / main domain / title, line, pipeline, status, and people and organisations are
  found by every member.
