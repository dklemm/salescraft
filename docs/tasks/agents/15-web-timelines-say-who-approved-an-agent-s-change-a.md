---
title: 'Web: timelines say who approved an agent''s change, and the audit trail reads the history query'
proposal: docs/proposals/agents.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: ['web/src/features/timeline/,web/src/i18n/locales/,web/e2e/'] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/11]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/timeline/Timeline.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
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
