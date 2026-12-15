---
title: 'Activities, notes, Today, timeline'
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/migrations/, server/internal/activity/, server/internal/deal/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/05]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [3.6, 3.7, 4.4, 5.3]   # the docs/SPEC.md section(s)
acceptance: [server/internal/activity/activity_test.go, server/internal/activity/note_test.go, server/internal/activity/today_test.go, server/internal/activity/timeline_test.go, server/internal/deal/flags_property_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T02:39:25.111Z'
base: 56e9951f6af26d3284cbf35f28a777aabf3feb65
built: '2026-12-15T03:08:03.996Z'
built-tree: 3d8f5948170d6fe6be1618ea262fd3b4fbff95f3
units: [api-contract, server-core, server-crm, server-store, web]
blocked-by:
---

## Brief

Step 6 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1 day:

Activities, notes, Today, timeline: migration 00009; activity types; `activity.*` (complete with next), `note.*`; next-activity and rotting flags on deals and board; `GET /v1/activities`, `/v1/today`, `/v1/timeline` (line-filtered events, attribution)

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

- `server/internal/activity/activity_test.go`
- `server/internal/activity/note_test.go`
- `server/internal/activity/today_test.go`
- `server/internal/activity/timeline_test.go`
- `server/internal/deal/flags_property_test.go`
- `server/internal/store/isolation_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Spec: R-3.6.11 (flags), R-3.7.1 to R-3.7.10, §4.4 "Activities and notes" (migration 9), §5.3 routes
  and codes. Decisions: docs/decisions/2026-12-15-deal-flags-and-due-states-computed-in-go-in-the-reader-s-tim.md,
  docs/decisions/2026-12-15-timeline-read-as-one-sql-union-over-notes-done-activities-an.md.
- Conventions: activity types live in package `activity`; the exported stuttering names
  (`ActivityType`, `ActivityTarget`, ...) keep the OpenAPI schema names distinct (`deal.Target` exists);
  `deal.LivePerson`/`LiveOrganisation` exported for the activity commands; the deal reader takes a
  clock and a zone (`WithClock`, `In`).
- Assumptions built (marked in the spec, to be listed in docs/assumptions/crm-core.md by the workflow):
  an activity links at least one record; links do not change after create; a next activity's assignee
  defaults to the completed one's; completing a done one still creates the `next`; notes are edited by
  their author only, deleted by author, owner, admin or system; a timed activity is overdue once its
  time passes; idle days are calendar days in the reader's zone and a deal rots at the threshold;
  completing touches the deal without a version bump; `tz` defaults to UTC, command answers use UTC;
  Today lists at most 100 each and `businessLine` keeps activities linked to no deal; activity and note
  events are left out of the timeline; actor names only for people; archived types stay on their
  activities; activities and notes of an archived line are not changed; icon is a free icon name.
- Tests beyond the acceptance files: activity/rest_test.go (every command over REST),
  activity/scope_property_test.go (line scope property across list, Today, timelines, commands),
  app/activities_test.go (the queries over REST, `tz` and parameter errors), store/activities_test.go
  (migration 9's constraints).
