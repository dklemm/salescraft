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

- [ ] **A8. In the pipeline report, which rows are listed without deals, and what does groupBy=none answer?** — built (task reports/01 · server/internal/report/pipeline.go (pipelineRows); docs/SPEC.md R-3.16.7 (marker #a8))
  The proposal requires empty stages only; it says nothing about empty pipelines, lines or owners, or about the shape of `none`.
  - [x] Only stages are listed with zero figures (every stage of the pipeline); rows by pipeline, line or owner exist only for groups with open deals; groupBy=none answers no rows, the total alone _(recommended, built)_
  - [ ] List every pipeline or line in scope too, empty ones with zeros
  - [ ] groupBy=none answers one row equal to the total
  - [ ] Other:

- [ ] **A9. How does a report that runs past its 10 s statement timeout answer?** — built (task reports/01 · server/internal/report/report.go (read, ErrTimeout); docs/SPEC.md R-3.16.6 (marker #a9))
  command.Error has no kind that maps to 503, and httpapi is not among the paths this task owns, so the proposal's 503 could not be built here.
  - [x] 500 internal, logged once at error level by the HTTP adapter (ErrTimeout wraps the Postgres cancellation) _(recommended, built)_
  - [ ] 503 report_timeout, as the proposal says (needs a status mapping in server/internal/httpapi, outside this task's paths)
  - [ ] Other:

- [ ] **A10. What does 'a period of at most 5 years' mean exactly?** — built (task reports/01 · server/internal/report/period/period.go (New, MaxYears); docs/SPEC.md R-3.16.5 (marker #a10))
  The proposal marks the 5-year limit as a convention and does not define its edge.
  - [x] `to` must be before `from` plus 5 calendar years (e.g. 2027-01-01 to 2031-12-31 is accepted, to 2032-01-01 is refused; from 29 Feb 2024 the limit is 28 Feb 2029) _(recommended, built)_
  - [ ] `to` may equal `from` plus 5 years (one extra day)
  - [ ] A limit in days (e.g. 1,826)
  - [ ] Other:

- [ ] **A11. What role does the chart's SVG take: a group named by the caption, or role="img" as the proposal says?** — built (task reports/05 · web/src/ui/charts/BarList.tsx, ColumnChart.tsx; docs/SPEC.md R-5.1.17 (marker #a11))
  Screen readers hide everything inside role="img", so the bars the proposal makes focusable and named by their values would not be exposed. A group keeps both.
  - [x] A group (role="group") named by the caption; each bar or column is its own named element (role="img", or role="button" when it can be selected) _(recommended, built)_
  - [ ] role="img" on the whole chart, labelled by the caption (the proposal's wording)
  - [ ] Other:

- [ ] **A12. How does the keyboard reach a chart's bars: one tab stop per chart with arrow keys between bars, or every bar its own tab stop?** — built (task reports/05 · web/src/ui/charts/behaviour.tsx (useRovingFocus); docs/SPEC.md R-5.1.17 (marker #a12))
  A weekly forecast has 13 to 52 columns. As separate tab stops they would make tabbing past a chart slow. The proposal only says every bar is focusable.
  - [x] One tab stop per chart (roving tabindex); Arrow keys move between bars, Home and End go to the first and last, Enter or Space select _(recommended, built)_
  - [ ] Every bar and column is a tab stop
  - [ ] Other:

- [ ] **A13. Which four chart colours, and how is the lighter bar behind drawn?** — built (task reports/05 · web/src/ui/charts/charts.module.css (.chart1-.chart4, .outline); docs/SPEC.md R-5.1.17 (marker #a13))
  The proposal says the colours are built from the accent and greys and checked at 3:1. It does not name them. A reduced-opacity fill would fail 3:1, so the pale fill gets an outline that passes.
  - [x] indigo (accent-9); deep indigo, light indigo in dark (accent-12/11); grey (gray-10/9); amber (amber-11/9). The bar behind is a pale fill (--bg-hover) with an outline in its colour _(recommended, built)_
  - [ ] Other accent and grey steps, or line colours, with the bar behind drawn in a reduced-opacity solid
  - [ ] Other:

- [ ] **A14. What is the default groupBy of the forecast and the won/lost report?** — built (task reports/02 · server/internal/report/params.go (groupingIn); docs/SPEC.md R-3.16.8)
  The proposal lists pipeline, businessLine and owner as groupings for these reports but names no default. The pipeline report's default (stage or pipeline) does not carry over.
  - [x] none: no rows, only the buckets and totals _(recommended, built)_
  - [ ] owner
  - [ ] pipeline (as the pipeline report without a pipeline)
  - [ ] Other:

- [ ] **A15. Does groupBy also split the overdue and undated deals of the forecast into rows?** — built (task reports/02 · server/internal/report/forecast.go (ForecastApart.Rows); docs/SPEC.md R-3.16.9)
  The proposal says groupBy 'splits each bucket'. Overdue deals are the ones to update, so showing whose they are seemed useful.
  - [x] yes: overdue and undated get rows by the grouping too _(recommended, built)_
  - [ ] no: only the buckets are split
  - [ ] Other:

- [ ] **A16. How long is a day in a sales cycle?** — built (task reports/02 · server/internal/report/winloss.go (cycleOf); docs/SPEC.md R-3.16.8)
  The proposal says close time minus created_at, in days to one place, without defining a day across DST changes.
  - [x] 24 hours (close time minus creation in exact microseconds, divided by 86,400 s), whatever a DST change did in between _(recommended, built)_
  - [ ] calendar days in the reader's zone
  - [ ] Other:

- [ ] **A17. What happens when a rate's numerator or denominator (e.g. wonMinor + lostMinor) is beyond 2^53-1, even though each figure fits?** — built (task reports/02 · server/internal/report/report.go (newRate); docs/SPEC.md R-3.16.6)
  Rates must carry their numerator and denominator as exact integers, and the JSON API answers integers exactly only up to 2^53-1.
  - [x] 422 amount_out_of_range, as for any figure the API cannot answer exactly _(recommended, built)_
  - [ ] answer the rate with a null value
  - [ ] Other:

- [ ] **A18. Which query ids and MCP tool names do the forecast and the won/lost report get?** — built (task reports/02 · server/internal/app/reports.go; api/openapi.yaml)
  The proposal (§3.4) says the ids are chosen so the tool names come out as §3.13's; the MCP adapter (agents/09) is not built yet.
  - [x] forecast and win_loss, so the MCP adapter's '.' to '_' rule gives the tool names of SPEC §3.13 _(recommended, built)_
  - [ ] forecast.get / win_loss.get, with step 4 renaming the tools
  - [ ] Other:

- [ ] **A19. What does the conversion report answer when no pipeline is given?** — built (task reports/03 · server/internal/report/conversion.go (Reader.Conversion); docs/SPEC.md R-3.16.11 (marked as an open question in docs/assumptions/reports.md about the conversion report without a pipeline))
  The proposal requires a pipeline for the stage funnel, but lead conversion doesn't depend on one. Agents (conversion_rates) and the Reports page can read lead conversion before a pipeline is chosen. The funnel is left out rather than sent as null, because huma can't mark an object field nullable.
  - [x] Lead conversion only; the funnel is left out of the answer _(recommended, built)_
  - [ ] 422 invalid_input: pipeline is required (the proposal says the funnel needs a pipeline)
  - [ ] Other:

- [ ] **A20. Which lead sources does the conversion report list?** — built (task reports/03 · server/internal/report/conversion.go (leadConversion); docs/SPEC.md R-3.16.11 (marked as an open question in docs/assumptions/reports.md about which lead sources are listed))
  The proposal says 'by source' without saying whether empty sources appear. This matches the other reports, which list only groups that have data (a8).
  - [x] Only sources that have leads in the period, alphabetical (agent, api, import, ingest, manual) _(recommended, built)_
  - [ ] All five sources every time, with zeros where there are none, in the schema's order
  - [ ] Other:

- [ ] **A21. How does GET /v1/reports/deals say which figure it is listing?** — built (task reports/04 · server/internal/report/deals.go (DealsInput, resolve); server/internal/store/queries/reports.sql (ReportDealList); docs/SPEC.md R-3.16.12)
  The proposal lists what identifies a figure but not the parameters' shape. One `when` setting makes meaningless combinations impossible, and `expected` starts at today, as the forecast's open buckets do.
  - [x] One `when` setting (closed, expected, overdue, undated, entered) with from/to/tz; contradictory combinations are refused with 422 _(recommended, built)_
  - [ ] Separate `overdue` and `undated` yes/no flags and two date ranges (closedFrom/To, expectedFrom/To), as the proposal lists the ingredients
  - [ ] Other:

- [ ] **A22. Should the deals behind a figure also filter by lost reason and by 'no owner'?** — built (task reports/04 · server/internal/report/deals.go; docs/SPEC.md R-3.16.12)
  Without them, the won/lost report's lost-reason rows and the pipeline report's no-owner row could not show their deals.
  - [x] Yes: `lostReason` (404 lost_reason_not_found if it doesn't exist) and `unowned` (not allowed together with `owner`) _(recommended, built)_
  - [ ] No: only the proposal's list, so the lost-reason rows and the no-owner row can't be opened
  - [ ] Other:

- [ ] **A23. What does a `reachedStage` that is not a stage of the given pipeline answer?** — built (task reports/04 · server/internal/report/deals.go (reachedPosition))
  The stage must belong to the pipeline to have a position in its funnel.
  - [x] 404 stage_not_found, the same as a stage that doesn't exist or is in a line the reader can't see _(recommended, built)_
  - [ ] 422 invalid_input
  - [ ] Other:

- [ ] **A24. In what order are the deals behind a figure listed when several have the same value?** — built (task reports/04 · server/internal/store/queries/reports.sql (ORDER BY value_minor DESC, id DESC); docs/SPEC.md R-3.16.12)
  The proposal says largest value first and does not say how to order deals of equal value.
  - [x] Largest value first, then newest _(recommended, built)_
  - [ ] Largest value first, then by title
  - [ ] Other:

- [ ] **A25. With when=closed, expected or entered and no from/to, which period is read?** — built (task reports/04 · server/internal/report/deals.go (resolve))
  This keeps the reports and the list of deals behind them consistent.
  - [x] This calendar quarter in tz, as the other reports do (R-3.16.5) _(recommended, built)_
  - [ ] Require from and to (422 without them)
  - [ ] Other:

- [ ] **A26. report_deals promises 'the largest value first', but deals in different currencies are ranked by raw minor units, which also decides which 200 survive truncation** — built (api/openapi.yaml:30069)
  Review (contracts): ReportDealList orders by `d.value_minor DESC, d.id DESC` (server/internal/store/queries/reports.sql, ReportDealList) whatever the currency. A figure that counts deals without being split by currency (for example a count, or a call with no `currency`) mixes currencies. In that case a JPY 3,000,000 deal (3,000,000 minor units, about EUR 18,000) ranks above a EUR 25,000 deal (2,500,000 minor units). When there are more than 200 deals, `truncated` cuts the list, so the deals the contract calls 'the largest' are not the ones listed. SPEC R-3.16.12 and the contract say 'the largest value first, then the newest'. Assumption A24 only settles ties of equal value. Nothing in the spec says how values in different currencies compare, and the product rule is 'never added across, no conversion'.
  - [x] Keep the order as built and state it in the contract and in SPEC R-3.16.12: across currencies, deals are ordered by their minor-unit amount, with no conversion. Then 'largest value first' no longer claims more than the server does, and the order can still be changed later. _(recommended, built)_
  - [ ] Keep ordering by raw minor units across currencies (current behaviour)
  - [ ] Keep the order, and state in the contract and the spec that values in different currencies are compared by their minor-unit amount, with no conversion
  - [ ] Order by currency first, then by value within each currency, then newest
  - [ ] Refuse a mixed-currency listing past 200 without currency (422)
  - [ ] Other:
  <!-- review: {"file": "api/openapi.yaml", "lens": "contracts", "title": "report_deals promises 'the largest value first', but deals in different currencies are ranked by raw minor units, which also decides which 200 survive truncation", "unit": "api-contract"} -->

- [ ] **A27. Is the report's business line kept in the address?** — built (task reports/06 · web/src/features/reports/ReportsPage.tsx (scope); docs/SPEC.md R-5.1.27)
  The proposal says both "the shell's line switcher" and "filters live in the URL". Every other page reads the line from the switcher.
  - [x] No: the line is the shell switcher's, as on Deals and Insights; the address keeps pipeline, owner, period, dates, interval, grouping, currency and kind _(recommended, built)_
  - [ ] Yes: a `line` parameter that is synced both ways with the switcher
  - [ ] Other:

- [ ] **A28. What happens to a pipeline in the address that belongs to another line than the switcher's?** — built (task reports/06 · web/src/features/reports/ReportsPage.tsx (visible / pipeline))
  This happens when a bookmark is opened under another line.
  - [x] It counts as no pipeline chosen (the picker shows "All pipelines") _(recommended, built)_
  - [ ] Send it anyway (the filters would combine to an empty report)
  - [ ] Switch the switcher to that pipeline's line
  - [ ] Other:

- [ ] **A29. What does "Last 12 months" cover?** — built (task reports/06 · web/src/features/reports/filters.ts (presetRange))
  The proposal lists the preset without defining it.
  - [x] This calendar month and the 11 whole months before it (12 whole monthly columns) _(recommended, built)_
  - [ ] The 365 days ending today
  - [ ] Other:

- [ ] **A30. Does the Forecast tab offer a grouping?** — built (task reports/06 · web/src/features/reports/ReportsPage.tsx (FilterBar))
  The forecast answer has rows per bucket but no total rows, and summing money across buckets in the client would be business logic.
  - [x] No: Forecast has interval only; grouping is offered on Pipeline and Won/lost (the API still supports it) _(recommended, built)_
  - [ ] Yes: show each bucket's rows, and the overdue and undated rows, in tables
  - [ ] Other:

- [ ] **A31. What does the won-and-lost chart show per bucket?** — built (task reports/06 · web/src/features/reports/WinLossTab.tsx)
  The proposal says "won vs lost per bucket". The tiles already show values.
  - [x] Counts of won and lost deals _(recommended, built)_
  - [ ] Won and lost value in the chosen currency and kind
  - [ ] Other:

- [ ] **A32. Which currency and kind do the charts show by default?** — built (task reports/06 · web/src/features/reports/filters.ts (chooseKey))
  When no line currency applies, comparing minor units across currencies only picks the default, the same way assumption a26 orders deals.
  - [x] The pipeline's line's (else the switcher's) default currency at its largest kind, else the largest key by minor units _(recommended, built)_
  - [ ] Always the largest key by minor units
  - [ ] Other:

- [ ] **A33. Do the deals behind a bar or a table row narrow to the chosen currency and kind?** — built (task reports/06 · web/src/features/reports/PipelineTab.tsx (open, rowQuery))
  A bar's count covers every currency, but its length shows one.
  - [x] No: a bar or row lists its group's deals in every currency; a value tile lists only its currency and kind _(recommended, built)_
  - [ ] Yes: every money bar narrows to the chosen currency and kind
  - [ ] Other:

- [ ] **A34. What does the Conversion tab show when no pipeline is chosen?** — built (task reports/06 · web/src/features/reports/ConversionTab.tsx)
  The server answers without a funnel when no pipeline is given (a19).
  - [x] A prompt to choose a pipeline, plus lead conversion _(recommended, built)_
  - [ ] Open the first pipeline of the line by default, as the deals board does
  - [ ] Other:

- [ ] **A35. Where does Reports sit in the sidebar, and with which shortcut?** — built (task reports/06 · web/src/features/shell/nav.ts; docs/SPEC.md R-5.1.2)
  The proposal says only "a sidebar entry".
  - [x] After Insights, with `g r` _(recommended, built)_
  - [ ] Elsewhere, or with another letter
  - [ ] Other:

- [ ] **A36. When is the "Add your first deal" empty state shown?** — built (task reports/06 · web/src/features/reports/PipelineTab.tsx)
  With a filter set, zeros are a real answer, not a new workspace.
  - [x] When the pipeline report has no open deals and neither a pipeline nor an owner is chosen _(recommended, built)_
  - [ ] Whenever there are no open deals, filtered or not
  - [ ] Other:

- [ ] **A37. What is the light/dark visual smoke of each Reports tab: a check that the page renders, or screenshot baselines compared pixel by pixel?** — built (task reports/07 · web/e2e/reports.spec.ts (the light and dark theme tests); docs/SPEC.md §4.6 browser suite text (marked as assumed 2026-12-17))
  Baselines would be files under web/e2e/__screenshots__/, outside this task's paths, and would need the reports API mocked (as decided for visual.spec.ts) so tests running alongside can't change the pictures.
  - [x] A render check: the theme is applied, axe passes, the chart is drawn, and a picture of each tab (and its drawer) is attached to the run's report without comparing it _(recommended, built)_
  - [ ] Screenshot baselines in web/e2e/__screenshots__/ made with make e2e-update, on mocked data with a fixed clock, like visual.spec.ts
  - [ ] Other:

- [ ] **A38. Where do the journeys get their data: the proposal says 'on the seeded workspace', but the e2e workspace has no demo data** — built (task reports/07 · web/e2e/reports.spec.ts (seed))
  Tests share one workspace and run in parallel, so only data each test creates itself gives exact figures to compare with the API.
  - [x] Each test creates its own line and deals through the API (the pattern every other journey uses), so the figures are its alone _(recommended, built)_
  - [ ] Run crmd admin seed-demo on the e2e workspace first and read its figures
  - [ ] Other:

## Settled
