# Assumptions: Reports (pipeline value and weighted forecast, won/lost, stage conversion, charts, agent analysis tools)

Proposal: [docs/proposals/reports.md](../proposals/reports.md) · its tasks: `discipline tasks list --proposal reports`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. Deals of different motions in one report: add SaaS ARR to consulting and generic values?** — built (docs/proposals/reports.md §Q1)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] keep them apart: every money figure is per currency and per kind, "ARR" (SaaS) or "Contract value" (consulting fees, generic amounts), never added _(recommended, built)_
  - [ ] add them per currency, as Pipedrive does
  - [ ] split by motion type (three kinds)
  - [ ] Other:

- [ ] **A2. How is stage conversion counted?** — built (docs/proposals/reports.md §Q2)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] the deals created in the period, each counted as having reached every stage up to the furthest it entered and a won deal as having passed them all, so the funnel never widens _(recommended, built)_
  - [ ] the stage moves made in the period, whatever the deal's age (shows activity, but a stage can exceed 100%)
  - [ ] Other:

- [ ] **A3. Where do overdue and undated open deals go in the forecast?** — built (docs/proposals/reports.md §Q3)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] apart, as "overdue" (expected close before today) and "no close date", in no month _(recommended, built)_
  - [ ] overdue deals counted in the current month, undated ones left out
  - [ ] Other:

- [ ] **A4. A deal won, reopened and lost again: how does it count?** — built (docs/proposals/reports.md §Q4)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] once, by its current status at its latest close _(recommended, built)_
  - [ ] every close counts in its own period (needs a close history in crm-core)
  - [ ] Other:

- [ ] **A5. Periods: calendar or fiscal, and the default?** — built (docs/proposals/reports.md §Q5)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] calendar quarters and years, ISO weeks from Monday, default "this quarter" _(recommended, built)_
  - [ ] a fiscal year start set per workspace
  - [ ] default "last 30 days"
  - [ ] Other:

- [ ] **A6. Who sees reports?** — built (docs/proposals/reports.md §Q6)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] every member and agent, for the lines they may see, including other owners' figures _(recommended, built)_
  - [ ] members see only their own deals' figures; owners and admins see all
  - [ ] Other:

- [ ] **A7. Export?** — built (docs/proposals/reports.md §Q7)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] none in v0.1.0: the REST answers, the MCP tools and the `query` tool take the data out _(recommended, built)_
  - [ ] a CSV download of each report's table
  - [ ] Other:

## Settled
