---
title: 'Web: timelines say who approved an agent''s change, and the audit trail reads the history query'
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/timeline/, web/src/i18n/locales/, web/e2e/, web/src/features/approvals/Approvals.test.tsx, web/src/features/agents/api.ts] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/11]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/timeline/Timeline.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T21:21:52.408Z'
base: 317feb77878e78e14bac03eb37853ad575dd72c3
built: '2026-12-16T21:48:45.461Z'
built-tree: a4d8ae36fb102e335b87c1621150072eadde6fc4
units: [web-agents, web-crm, web-e2e, web-i18n]
blocked-by:
---

## Brief

Left from agents/11 (and agents/07's audit-trail note), which own no timeline paths:
- Every timeline (person, organisation, deal, lead) attributes a change an agent made as "by <agent>",
  and one a person approved as "by <agent>, approved by <person>" (docs/SPEC.md R-3.13 audit trail,
  proposal agents §3.2), as the agent's own Activity tab in features/agents already does.
- The audit-trail view reads the history query agents use (GET /v1/analysis/history, R-3.13.9).
- Copy in all 12 locales (written for each market); tests in Timeline.test.tsx, and the agents journey
  in web/e2e checks one approved change on the deal's timeline.

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Timelines (deal, person, organisation) name an agent by its name for owners and admins (read from
  `GET /v1/agents`, which only they may list) and as "An agent" for members; an approved proposal's event
  says "Approved by <person>" ("a former member" when no longer listed). Assumption: agent names for
  members need the server to add the agent's name to `Actor` (outside this task's paths).
- The History section has two tabs, "Everything" and "Audit trail"; the audit trail reads
  `GET /v1/analysis/history` (entityType, entityId, limit 50, cursor) and says "By <actor>" or
  "By <agent>, approved by <person>". Decision: docs/decisions/2026-12-16-a-record-s-audit-trail-is-a-second-view-of-its-timeline-read.md.
- Not built: a lead's timeline: the web has no lead timeline view in this task's paths (the lead drawer is
  features/leads).
