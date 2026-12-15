---
title: ProspectLists and touches
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/prospect/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/01, crm-core/04, crm-core/06] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/prospect/lists_test.go, server/internal/prospect/touch_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T13:54:08.969Z'
base: c2df16ca58e5cce55909bb8c8c44e1796ad2fae3
built: '2026-12-15T14:19:29.576Z'
built-tree: d364b09084418ef8600cdf1d007e5727b9a7d495
units: [api-contract, server-core, server-inbound, server-store, web]
blocked-by:
---

## Brief

Step 11 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

ProspectLists and touches: `prospect_lists`, `prospect_list_members`, `prospect_list.*`, `touch.log` (outreach-scoped), activity types `linkedin`/`sms`, queries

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

- `server/internal/prospect/lists_test.go`
- `server/internal/prospect/touch_test.go`
- `server/internal/command/outreach_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Package `server/internal/prospect`: `prospect_list.create|update|archive|unarchive|add_members|
  remove_members|set_member_status`, `touch.log`, queries `GET /v1/prospect-lists` and
  `GET /v1/prospect-lists/{id}/members` (docs/SPEC.md R-3.11.1 to R-3.11.5). Migration 14:
  `prospect_lists`, `prospect_list_members` (RLS, isolation fixtures), `activities.direction`.
- Decisions: docs/decisions/2026-12-15-logged-touches-are-activities-written-by-package-prospect-ou.md,
  docs/decisions/2026-12-15-prospect-list-add-members-names-the-list-s-line-and-channel-.md.
- Assumptions built on (reported for docs/assumptions/inbound.md, numbered a27 to a35 in the spec's
  markers in the order reported): add_members names the list's line and channel (a27); linkedin/sms
  registered lazily as workspace types (a28); touch summary required, subject its first line (a29);
  the touch activity's time, assignee and line (a30); a touch's channel may differ from its list's
  (a31); list names unique per line including archived lists (a32); member commands by member id,
  no version, removal deletes the row (a33); the queries' shape (a34); an archived list takes no
  changes or touches (a35).
- Follow-ups outside this task's paths: person and organisation merges (package contact) do not move
  list members to the survivor; the timeline shows a touch's event beside its activity (package
  activity filters only activity and note commands); the activity queries do not show `direction`.
- Acceptance `server/internal/command/outreach_test.go` lies outside this task's `owns` (and outside the
  paths docs/proposals/inbound.md §6 gives step 11). Its registry test was written by inbound/01 and
  already names `touch.log` and `prospect_list.add_members`; this step's half (the real prospect
  commands register and their inputs implement `OutreachScoped`, targets complete) is
  `TestOutreachCommandsAreScoped` in `server/internal/prospect/lists_test.go`. The file is unchanged:
  either the acceptance entry moves to that test or `owns` gains `server/internal/command/`.
