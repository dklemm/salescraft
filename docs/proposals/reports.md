---
title: Reports (pipeline value and weighted forecast, won/lost, stage conversion, charts, agent analysis tools)
status: built                # proposal | accepted | building | built | dropped
date: 2026-12-14
area: [reports, agents]
decisions: [docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md, docs/decisions/2026-12-14-visual-direction-crisp-and-modern-design-system-light-and-da.md]                # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

Wille Faler, 2026-12-14: "build the entire scope of the app, using discipline", and, after seeing the
foundation's screens, "the look-and-feel is a bit uninspiring. Can we make it more attractive?" He chose
"All of v0.1.0" and "Accept with recommendations" (decision "Build all of v0.1.0 now, as five proposals
accepted with the agent's recommendations"): the agent writes and accepts this proposal on its
recommendations, every open question is built on the recommendation and listed in
`docs/assumptions/reports.md` for Wille to tick, and the build loop builds it unattended.

This is the fifth and last v0.1.0 proposal (after `design-system`, `crm-core`, `inbound` and `agents`):
SPEC §7 "Basic reports: pipeline value and weighted forecast, stage conversion, won/lost", per business
line, pipeline, owner and period, with charts in the crisp design system (decision "Visual direction:
crisp and modern design system, light and dark"), and the same figures as the agents' analysis tools of
SPEC §3.13 (`pipeline_snapshot`, `conversion_rates`, `win_loss`, `stage_durations`).

## Summary

- **Four reports, one definition each**, computed in SQL inside the reader's tenant transaction with
  their business-line scope applied, and returned as typed query answers: **pipeline** (open deals now:
  count, value, weighted value by stage, pipeline, line or owner), **forecast** (won so far plus
  weighted open value by expected-close week, month or quarter, with overdue and undated open deals
  apart), **won/lost** (counts, values, win rate, average won deal, sales cycle, lost reasons, over a
  period and as a series), **conversion** (a stage funnel for one pipeline over the deals created in a
  period, plus lead-to-deal conversion by source). Time spent per stage is the agents proposal's
  `stage_durations` query, shown beside the funnel, not built twice.
- **Money stays exact and unconverted:** integer minor units per ISO 4217 currency, never added across
  currencies (D15), and SaaS ARR kept apart from contract values (Q1). The weighted value is crm-core's
  per deal (value × stage probability, half-even), summed, so a report's stage totals equal the board's.
- **Stage history from crm-core's `deal_stage_changes`** (written in the same command as each move), so
  no event JSON is parsed; no new tenant tables.
- **Periods** are calendar dates in the reader's IANA time zone (`tz`, crm-core's convention, UTC when
  absent), resolved to instants and buckets once, in Go, so Postgres and Go never disagree about a
  month's edges or a DST day.
- **REST and MCP from the same definitions:** `GET /v1/reports/{pipeline,forecast,win-loss,conversion,
  deals}`, which the agents proposal's MCP adapter turns into tools from the query definitions
  (`pipeline_snapshot`, `forecast`, `win_loss`, `conversion_rates`, `report_deals`), with the parity
  test covering them.
- **Charts hand-rolled in SVG** (no chart library): four small components on the design system's
  tokens, each with a data table, keyboard-reachable values, non-colour encodings, light and dark.
- **A Reports page** with tabs, filters kept in the URL, empty states that lead to the first deal or
  pipeline, and every figure clickable through to its deals.
- **Verification:** a pure Go reference model and rapid property tests comparing it with the SQL on
  real Postgres; hand-computed golden cases; line-access and cross-tenant properties; equality with the
  board's totals; fast-check for scales; a Playwright journey.
- Effort: 7 steps, about 5.5–6.5 days of agent build time, in the order of §6 (server steps 1–4, the charts
  in parallel, then the page and the journey).

## Assumptions

Each is also a question in §Q; the recommended option is what will be built unless answered otherwise.

- SaaS ARR and contract values (consulting fees, generic amounts) are reported apart, never added (Q1).
- Stage conversion follows the deals created in the period, counting a deal as having reached every
  stage up to the furthest it entered, and a won deal as having passed them all (Q2).
- Open deals whose expected close date has passed are shown apart as overdue, undated ones as "no
  close date", neither in any month of the forecast (Q3).
- A reopened deal counts once, by its current status and latest close (Q4).
- Calendar quarters and ISO weeks (Monday); the default period is this quarter (Q5).
- Every member and agent sees reports for the lines they may see, including other owners' figures (Q6).
- No CSV export in v0.1.0; REST, MCP and the `query` tool cover taking data out (Q7).

Settled elsewhere and followed here: the weighted value is value × the stage's win probability with no
per-deal override (crm-core Q11); lost reasons are a list per workspace (crm-core Q2); "today" and
periods are read in the reader's time zone sent as `tz`, UTC when absent (crm-core §3.2 *(convention)*);
reports group by currency without FX (D15).

## Purpose fit

SPEC §0: the team should use the CRM "daily instead of Pipedrive or spreadsheets"; the weekly look at
pipeline and forecast is the part most often kept in a spreadsheet beside the CRM. It also serves "their
own AI agents do the work and the analysis": the agents' analysis tools (§3.13) and the people's charts
are the same queries, so an agent's weekly pipeline review (the example job in §3.13) quotes the numbers
a person sees. Several business lines with different motions are the product's premise; reporting per
line and per currency without FX (D15) keeps a consultancy's fees and a product's ARR honest side by
side. Touches no non-goal: reports read the CRM's own deals; no accounting, no invoicing.

## 1. Current state

- **Built (foundation):** query routes `httpapi.Query` / `DefineQuery` / `MountQueries`
  (`server/internal/httpapi/queries.go:17-111`); the reader's line scope `workspace.Scope` / `ScopeOf`,
  filtered in SQL as `(@all_lines OR business_line_id = ANY(@lines))`
  (`server/internal/workspace/queries.go:62-78`); the tenant transaction (`server/internal/store/store.go`);
  the catalog-driven isolation test (`server/internal/store/isolation_test.go:228-400`); the web's
  router (`web/src/app/router.tsx`), TanStack Query, ICU catalogues (`web/src/i18n/locales/<locale>/`)
  and `web/src/i18n/format.ts`.
- **Built by the earlier v0.1.0 proposals** (read, not changed, by this one):
  - `design-system`: tokens (light and dark), shared components (tabs, tables, drawers, segmented
    controls, empty states, skeletons, toasts), the sidebar shell, and Playwright (`make e2e`).
  - `crm-core` (docs/proposals/crm-core.md §3.1–3.4): `business_lines.default_currency`; `pipelines`
    (`motion_type`, `archived_at`); `stages` (`position`, `win_probability` 0–100); `deals` (`status`,
    `owner_id`, `currency`, `value_minor` computed by the command, `expected_close_date`, `won_at` /
    `lost_at`, `lost_reason_id`, `created_at`, `deleted_at`); `deal_stage_changes` (deal, from and to
    stage, at, actor; append-only, written by the command that moves the deal, "what `reports` reads for
    conversion and stage durations"); `lost_reasons`; `server/internal/money` (`MulRound`, half-even);
    typed query inputs for `DefineQuery` (crm-core/01); `GET /v1/deals` (filters `pipeline`, `stage`,
    `status`, `owner`, `tag`) and the board's stage totals; the web's money formatting and record
    pickers (crm-core/09); `crmd admin seed-demo` with 120 days of backdated history.
  - `inbound` (docs/proposals/inbound.md): `leads` (line, `source`, `status`, `created_at`; inbound/02).
  - `agents` (docs/proposals/agents.md §3.5, §3.6): the MCP adapter generating a tool from every query
    (`deals.list` → `deals_list`) with untrusted-text marking and the parity test (agents/09); the read
    policy `auto`; the analysis query `stage_durations` (pipeline, period: median and p75 days per stage;
    agents/07), and the `query` tool's `analytics` views. agents §1 says "`pipeline_snapshot`,
    `conversion_rates` and `win_loss` come with `reports` and reach MCP automatically".
- **Missing:** the pipeline, forecast, won/lost and conversion reports, charts, and the Reports page.

## 2. Requirements and sources

- **SPEC §3.4, D3, D15:** a deal's value follows its motion (consulting: fixed fee, rate × units, or
  monthly × months; SaaS: ARR = MRR × 12; generic: the amount); every deal has a currency; v0.1 reports
  group by currency, no FX.
- **SPEC §3.2, §3.6:** stages carry the win probability; deals are `open`, `won` or `lost`, with a
  lost reason and an expected close date.
- **SPEC §2, R-2.6:** a reader with a chosen set of lines never sees a deal or lead of another line;
  a record in a hidden line answers as if it did not exist (`404 <thing>_not_found`).
- **SPEC §3.13:** `pipeline_snapshot` ("deals by stage, total and weighted values, by
  line/pipeline/owner"), `stage_durations`, `conversion_rates` ("stage-to-stage and lead-to-deal, over
  a period"), `win_loss` ("counts, values and reasons over a period"); stored text returned to agents
  as data.
- **CLAUDE.md:** money in integer minor units plus ISO 4217, rates as decimals, never floats; property
  tests for arithmetic; real Postgres; quiet logs; every tenant table isolated.
- **ISO 4217** exponents come from crm-core's `money` table and `GET /v1/currencies`; the web formats
  with `Intl.NumberFormat` (ECMA-402).
- **ISO 8601 weeks** start on Monday (ISO 8601-1:2019) **(verify)**.
- **IANA time zones:** Go's `time.LoadLocation` with the zone data crmd carries (crm-core validates
  `tz` the same way) **(verify)** that the distroless image resolves zones (`time/tzdata` embedded)
  before step 1.
- **Accessibility, WCAG 2.2 AA:** 1.1.1 (a text alternative for each chart: its data table), 1.4.1
  (colour is not the only encoding), 1.4.11 (non-text contrast 3:1), 2.1.1 (keyboard), 1.4.13
  (content on hover or focus) **(verify)** before step 5.
- **CSP (R-4.2.3):** `style-src 'self'`, no inline `<style>`: charts style through classes and SVG
  attributes only.
- **Sizes (review-context "performance"):** up to 5,000 open deals and 1M events per workspace; API p95
  under 300 ms.

## 3. Design

### 3.1 Terms every report uses *(definitions; each becomes a rule R-3.16.n in a new SPEC §3.16 "Reports")*

- **Deals in scope:** the workspace's deals (RLS), not deleted, whose line is in the reader's scope
  (`workspace.ScopeOf`), narrowed by the filters given: `businessLine`, `pipeline`, `owner`. A filter
  naming a line or pipeline the reader cannot see, or that does not exist, is `404
  business_line_not_found` / `404 pipeline_not_found` (R-2.6); an owner who is not a member is `404
  member_not_found`. A deal belongs to the line and pipeline it is in now. Archived pipelines count;
  deleted deals never do, in any report or in any history.
- **Value:** the deal's `value_minor` (§3.4, computed by crm-core) in its currency. A deal not yet
  priced (value 0 with `valueIncomplete`) counts in counts, adds 0, and is counted in `unpriced`.
- **Value kind** (Q1): `arr` for `saas_sales` deals (their value is ARR), `contract` for `consulting`
  and `generic`. Every money figure is keyed by `(currency, kind)`: `{currency, kind, amountMinor}`.
  Figures of different keys are never added; counts are.
- **Weighted value** of an open deal: crm-core's `MulRound(value, win_probability / 100)` (half-even),
  the same number the deal page shows; a weighted figure is the sum of its deals' weighted values, so
  totals equal the sum of their rows and the board's stage totals. In SQL by an immutable function
  `money_mul_round_pct(bigint, smallint)` (added by step 1 unless crm-core's board query has one),
  pinned to `money.MulRound` by a property test.
- **Close time:** `won_at` for won deals, `lost_at` for lost ones. A deal reopened and closed again
  counts once, at its latest close, with its current status (Q4); an open deal has none.
- **Period:** `from` and `to` are calendar dates, both included, read in `tz` (IANA, UTC when absent):
  the instants `[from 00:00, to + 1 day 00:00)` in that zone. `to` ≥ `from`; at most 5 years
  *(convention)*; otherwise `422 invalid_input`. **Buckets** (`interval`: `week` (ISO, from Monday),
  `month`, `quarter` (calendar)) cut the period at the zone's midnights; a first or last bucket cut by
  the period is `partial: true`. Package `server/internal/report/period` (pure Go) resolves periods,
  buckets and today; SQL receives bucket edges as arrays (instants for close times, dates for expected
  close dates) and never interprets a time zone, so Go's and Postgres's zone data cannot disagree.
- **Today:** the current date in `tz`.
- **Rates** are decimals in [0, 1], rounded half-even to 4 places and sent as JSON strings (never
  floats, CLAUDE.md "Money"), `null` when the denominator is 0, always with their numerator and
  denominator. **Durations** in days are decimal strings with one place.
- **Consistency:** a report reads in one read-only `REPEATABLE READ` tenant transaction, so its
  sections agree; `asOf` is that transaction's time.

### 3.2 The reports

Every answer echoes the filters it applied (with the period's instants and the zone), `asOf`, and the
names of what its rows are keyed by (stage, pipeline, line, owner, lost reason), which agents receive
marked as stored text (§3.13).

1. **Pipeline** (`GET /v1/reports/pipeline`; MCP `pipeline_snapshot`): the open deals in scope, now.
   `groupBy`: `stage` (needs `pipeline`; rows in stage order, empty stages included), `pipeline`,
   `businessLine`, `owner` or `none`; default `stage` with a pipeline, else `pipeline` *(convention)*.
   Per row and in total: `count`, `unpriced`, and per key: `totalMinor = Σ value`, `weightedMinor =
   Σ weighted`.
2. **Forecast** (`GET /v1/reports/forecast`; MCP `forecast`): a period and `interval` (default
   `month`); per bucket: **won** (deals in scope closed `won` with close time in the bucket: count,
   `Σ value` per key) and **open** (open deals whose expected close date is in the bucket and today or
   later: count, `Σ value`, `Σ weighted` per key). Apart from the buckets (Q3): **overdue** (open, expected
   close date before today, whatever the period) and **undated** (open, no expected close date), each
   with count, total and weighted. Filters as in 1; `groupBy` `owner`, `pipeline` or `businessLine`
   splits each bucket.
3. **Won/lost** (`GET /v1/reports/win-loss`; MCP `win_loss`): deals in scope, `won` or `lost`, close
   time in the period. `won`, `lost`, `winRate = won / (won + lost)` by count; per key: `wonMinor`,
   `lostMinor`, `winRateByValue = wonMinor / (wonMinor + lostMinor)`, `averageWonMinor =
   MulRound(wonMinor, 1 / won deals of that key)` (half-even); `salesCycleDays` of won deals (close time
   − `created_at`): `median` (`percentile_cont(0.5)` over exact intervals, then rounded) and `mean`;
   `lostReasons`: lost deals by `lost_reason_id` (archived reasons included), count and value per key,
   largest count first. `groupBy` as in 1 without `stage`; `interval` adds a series of the same figures
   per bucket.
4. **Conversion** (`GET /v1/reports/conversion`; MCP `conversion_rates`):
   - **Stage funnel** (`pipeline` required; Q2). A deal's **entries** into this pipeline's stages come
     from `deal_stage_changes` (each `to` stage, at its time) plus the stage it was created in (the
     first row's `from`, or its current stage if it never moved). The **cohort** is the deals in scope
     now in the pipeline whose first entry into it is in the period (for a deal created there: its
     creation; for one moved in: the move). A deal's **reach** is the highest current `position` among
     the stages of this pipeline it entered; a won deal reaches the last stage. `reached(s)` = cohort
     deals with reach ≥ position(s); `conversion(s → next) = reached(next) / reached(s)`; after the last
     stage, `won / reached(last)`. Also the cohort's `open`, `won`, `lost` and `winRate = won /
     cohort`. Entries into stages since deleted, or of another pipeline, do not count. Properties:
     `reached(first) = |cohort|`, `reached` never increases, every rate in [0, 1].
   - **Leads** (inbound's `leads`): leads in scope (their line) created in the period, by `source` and
     in total: `created`, `converted`, `disqualified`, `open` (`new` or `qualified`),
     `conversionRate = converted / created`. Owner and pipeline filters do not apply to leads (the
     answer says so).
5. **Stage durations** are the agents proposal's `stage_durations` (agents/07); the Conversion tab
   shows them beside the funnel for the same pipeline and period. Not built again here.
6. **The deals behind a figure** (`GET /v1/reports/deals`; MCP `report_deals`): the filters plus
   what identifies the figure (`status`, `stage`, `currency`, `kind`, a close-time or expected-close
   date range, `overdue`, `undated`, `reachedStage` with a cohort period; filters of 1–4), answering up to 200 deals by
   value descending with `truncated`; the items are crm-core's deal list items. crm-core's `GET
   /v1/deals` lacks the date, currency, kind and reach filters, hence this query.

### 3.3 Data

- **No new tenant tables.** Step 1 adds at most one migration: the function `money_mul_round_pct`
  (if crm-core has none) and the indexes the benchmarks show are needed, e.g. `deals (workspace_id,
  status, won_at)`, `deals (workspace_id, status, lost_at)`, `deals (workspace_id, status,
  expected_close_date)`, `deal_stage_changes (workspace_id, deal_id, at)` where crm-core has not made
  them. sqlc queries in `server/internal/store/queries/reports.sql`.
- The `query` tool's curated views (agents, D12) already cover deals and stage changes; this proposal
  adds none.

### 3.4 Server

- **Package `server/internal/report/`** (query layer; imports `store`, `command` for actors and errors,
  `workspace` for the scope, `money`): `params.go` (filters, period, `groupBy`, `interval`,
  validation), `period/` (pure), `model/` (a pure Go reference implementation of every report over
  in-memory deals and histories, used by tests as the oracle), one file per report.
- **Inputs** use crm-core's typed query inputs (query-string parameters by huma schema tags, published
  as OpenAPI parameters; `422 invalid_input` with every reason).
- **Authorisation:** no permission (`x-permission` absent): every member and agent reads, within their
  line scope (Q6); agents' reads follow the agents proposal's read policy (default `auto`).
- **Limits:** `SET LOCAL statement_timeout = '10s'` *(convention)*; a timeout is `503 report_timeout`,
  logged once at error level with the trace id (at our sizes it is a performance bug, not an expected
  outcome). Answers are `no-store` like every query's.
- **Observability:** crm-core's span `query <id>` and latency histogram per query id, plus attributes
  `report.group_by`, `report.interval`, `report.buckets`, `report.rows` (no ids, names or amounts);
  nothing logged on success or on 4xx.
- **MCP** (step 4): the agents adapter makes every query a tool named from its id, with the input and
  output schemas huma derives (E2) and stored text marked as data (§3.13). The report query ids are
  chosen so the tool names are §3.13's (`pipeline_snapshot`, `win_loss`, `conversion_rates`), named the
  same way agents/09 named `stage_durations` *(convention)*; each description defines its figures in the
  words of §3.1, so an agent reads the spec's definitions. The E11 parity test covers them.

### 3.5 Web

- **Charts** (`web/src/ui/charts/`, step 5), hand-rolled SVG on the design system's tokens (§4):
  - `scale.ts`: linear scales and "nice" ticks (1, 2, 5 × 10ⁿ, at most six, covering 0 and the
    maximum), band layout; pure and property-tested.
  - `BarList`: horizontal bars with label and value, and an optional lighter bar behind (pipeline:
    total behind weighted; funnel: reached, with the conversion between rows).
  - `ColumnChart`: vertical columns over buckets, stacked or grouped (forecast: won + weighted open;
    won vs lost per bucket).
  - `StatTile`: one figure, its label and, where it has them, numerator and denominator.
  - `ChartFrame`: a `<figure>` with caption, legend, the chart (`role="img"`, labelled by the caption)
    and a "Show as table" toggle rendering the same data as a real table (WCAG 1.1.1).
  - Every bar and column is focusable, its accessible name stating its values; hover or focus shows a
    tooltip that stays while hovered and closes on Escape (1.4.13). Series differ in colour and in fill
    (solid; a hatch pattern for weighted and lost: 1.4.1); colours are tokens `--chart-1…4` in
    `web/src/ui/charts/charts.css`, built with `light-dark()` from the design system's accent and greys
    and checked at 3:1 against both themes' surfaces (1.4.11). No inline styles (CSP); sizes by `viewBox` and a
    `ResizeObserver`; no animation under `prefers-reduced-motion`.
- **The Reports page** (`web/src/features/reports/`, step 6): a sidebar entry "Reports" and the routes
  `/reports/pipeline|forecast|win-loss|conversion` as tabs. A filter bar: the shell's line switcher (all
  lines or one), pipeline, owner (crm-core's pickers), period (presets this month, last month, this
  quarter, last quarter, this year, last 12 months, custom dates; Q5), interval, group by. Filters live
  in the URL's query string, so a report can be bookmarked or pasted into a message.
  - **Pipeline:** tiles (open deals, value, weighted) per key, a `BarList` by stage (or the chosen
    grouping), the table below.
  - **Forecast:** a `ColumnChart` of won and weighted open per bucket; tiles for overdue and undated
    deals, each opening its deals (overdue deals are the ones to update).
  - **Won/lost:** tiles (won value, won and lost counts, win rate, average won deal, median cycle), won
    vs lost per bucket, lost reasons as a `BarList`.
  - **Conversion:** the funnel as a `BarList` with the conversion between stages, median days per stage
    beside it (agents' `stage_durations`), lead conversion by source as tiles and a table.
  - **Currencies and kinds:** when a report holds several keys, a segmented control picks the one the
    charts show (default: the selected line's default currency, else the key with the largest value);
    tables show every key. Money via crm-core's formatter (exponent from `/v1/currencies`), axis ticks
    in compact notation, percentages and dates via `Intl`.
  - **Drill-through:** a click on a bar, column, tile or row opens a drawer with the deals behind it
    (§3.2.6), each linking to its deal page; a stage row also offers "Open on the board".
  - **Empty states that lead somewhere:** no pipeline → "Set up a pipeline" (owners and admins; members
    are told who can); no deals → "Add your first deal" (crm-core's quick add); nothing closed in the
    period → figures at zero with a one-click "Last 12 months".
  - **Loading and errors:** skeletons the size of the charts; errors with the trace id as the design
    system shows them; at phone width tiles stack and column charts scroll sideways.
- **Localisation:** `web/src/i18n/locales/<locale>/reports.json` in the 12 locales, written for each
  market (CLAUDE.md) with crm-core's terms ("deal", "stage", "pipeline", "weighted"); quarter and week
  labels as ICU messages per locale (e.g. "Q1 2027", "1. Quartal 2027", "T1 2027"); no hand-built
  number or date formats.

## 4. Options considered

- **Stage history: crm-core's `deal_stage_changes`** *(chosen; crm-core chose the table so that reports
  need not parse event JSON)* versus **a view over the event log** (the same moves, but JSON shapes and
  an expression index; the event stays the audit record).
- **Stage durations: the agents proposal's query** *(chosen: one definition)* versus a second one here.
- **Weighted value rounded per deal (half-even, as crm-core) and summed** *(chosen: equals the board and
  the deal page)* versus **rounded once per figure** (at most half a minor unit closer per row, but a
  report's stage total would differ from the board's by a cent, which reads as a bug).
- **Charts: hand-rolled SVG** *(chosen)*: four shapes, a linear scale and nice ticks are a few hundred
  lines we test with fast-check; no dependency (E6), nothing injecting styles against the CSP, full
  control of accessibility and of the tokens. **Recharts** (React plus d3 modules, a dozen packages,
  ~100 kB gzipped, partial accessibility; its tooltips and legends would be restyled anyway). **visx**
  (modular d3 wrappers, still several packages; we would write the components ourselves). **Chart.js /
  ECharts** (canvas: no element per bar, so keyboard access and text alternatives are separate work;
  ECharts ~300 kB). Revisit if reports grow into many chart types (v0.2's growth reports).
- **Reports computed in Go over loaded deals** instead of SQL: simpler code, but loads every deal and
  its history per request and repeats the scoping SQL already does; Go keeps the reference model for
  tests only.
- **Time zones in Postgres** (`AT TIME ZONE`) instead of bucket edges from Go: two zone databases that
  can differ by version; Go does it once.
- **Historical pipeline snapshots** (the pipeline as of a past date): not in "basic reports";
  `deal_stage_changes` makes it possible later.
- **FX conversion:** excluded in v0.1 (D15, SPEC §7 "Later").

## 5. Tests and verification

- **Pure Go:** `report/period` (rapid: buckets contiguous, ordered, covering the period exactly, none
  empty; a day across a DST change stays one day of 23 or 25 hours; ISO weeks start on Monday; `from` =
  `to` is one day; golden quarters in Europe/Zurich, America/New_York and Pacific/Chatham); parameter
  validation tables; `money_mul_round_pct` equals `money.MulRound` for random values and probabilities
  (rapid, on Postgres).
- **Oracle property tests on real Postgres** (rapid on the `testutil` Postgres, about 100 checks per
  report *(convention)*): random workspaces (lines, pipelines of each motion, stages with probabilities
  0–100, deals with values up to 10¹³ minor units in several currencies, histories of moves, pipeline
  changes, wins, losses, reopens and deletions with timestamps across DST edges, leads by source)
  inserted as fixtures, then every report, filter, `groupBy` and `interval` compared field by field
  with the Go reference model. Invariants checked directly: weighted ≤ total per key; weighted = total
  when every probability is 100, 0 when 0; rows sum to the total (counts and amounts); buckets sum to
  the period's figures; won/lost over `[a, c)` equals `[a, b)` plus `[b, c)`; reach never increases;
  every rate in [0, 1] or `null`.
- **Line access and tenancy:** a reader with chosen lines gets exactly the report of a workspace holding
  only those lines' deals (property); a hidden line or pipeline in a filter is the same 404 as a missing
  one; another workspace's deals never count.
- **Golden cases** (`server/internal/report/golden_test.go`): a hand-built workspace (Consulting in EUR
  with fixed-fee, T&M and retainer deals; Product X in CHF and EUR with SaaS deals; a generic pipeline;
  a reopened deal; a deal moved between pipelines; an unpriced deal; a deal deleted), each expected
  figure computed by hand with its arithmetic in comments; the same numbers become the worked examples
  of SPEC §3.16.
- **Against crm-core:** on the seeded demo workspace (`seed-demo`, real commands and backdated stage
  changes), the pipeline report by stage equals the board's stage totals for every pipeline, and the
  funnel and durations equal the reference model over the same rows.
- **HTTP:** parameters, 422s, 404s, `no-store`, the operations in `api/openapi.yaml` without
  `x-permission`; **MCP:** each tool's input schema and answer equal the REST answer for the same actor
  (parity), an agent with chosen lines sees only those lines, names are returned as data.
- **Performance:** a benchmark per report at 5,000 open deals, 50,000 closed deals and 200,000 stage
  changes, p95 under 300 ms (in the slow suite).
- **Logs:** tests fail on unexpected error logs; the timeout test asserts its one error log.
- **Web (Vitest + fast-check):** scales (ticks ascending, ≤ 6, cover 0 and the maximum, steps in
  {1, 2, 5} × 10ⁿ; bars never negative or outside the plot for any data); each chart's table, accessible
  names and legend; keyboard focus shows the tooltip and Escape closes it; filters ↔ URL round trip;
  empty states and their actions; the currency default; catalogue parity across the 12 locales.
- **Playwright (`make e2e`, `web/e2e/reports.spec.ts`):** on the seeded workspace: open Reports from the
  sidebar; the pipeline figures equal the API's; switch tabs; change period and line; open the deals
  behind a forecast column and go to a deal; keyboard through a chart; a member with one line sees only
  that line; no console errors; light and dark visual smoke of each tab.
- **Smoke (`make smoke`):** the owner reads `GET /v1/reports/pipeline` (200) on the seeded stack.

## 6. Build steps

Steps 1–4 share `server/internal/report/`, `server/internal/app/` and `api/`, so they run in order;
step 5 can run beside them. Step 4 depends on `agents/09` (the MCP server, tools from queries, parity
test); step 6 reads `agents/07`'s `stage_durations` through it.

| # | Step | Owns (paths) | Depends on | Acceptance (test files) | Estimate |
|---|---|---|---|---|---|
| 1 | Report groundwork and the pipeline report: `report` package (params, pure `period`, reference `model`, oracle and golden harness), `money_mul_round_pct` and indexes if missing, `GET /v1/reports/pipeline`, equality with the board, benchmark; SPEC §3.16 terms and rules | `server/internal/report/`, `server/internal/store/`, `server/migrations/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `crm-core/12` | `server/internal/report/period/period_test.go`, `server/internal/report/pipeline_test.go`, `server/internal/report/golden_test.go`, `server/internal/report/weighted_test.go` | 1–1.5 days |
| 2 | Forecast and won/lost: buckets, overdue and undated, win rates, average won deal, sales cycle, lost reasons, series; `GET /v1/reports/forecast`, `GET /v1/reports/win-loss`; oracle properties, golden figures, benchmarks; SPEC §3.16 | `server/internal/report/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `reports/01` | `server/internal/report/forecast_test.go`, `server/internal/report/winloss_test.go`, `server/internal/report/golden_test.go` | 1 day |
| 3 | Conversion: stage funnel from `deal_stage_changes` (cohort, reach, rates), lead conversion by source; `GET /v1/reports/conversion`; oracle properties, golden figures, benchmark; SPEC §3.16 | `server/internal/report/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `reports/02`, `inbound/02` | `server/internal/report/conversion_test.go`, `server/internal/report/golden_test.go` | 1 day |
| 4 | The deals behind a figure (`GET /v1/reports/deals`) and MCP: query ids giving the tools `pipeline_snapshot`, `forecast`, `win_loss`, `conversion_rates`, `report_deals`, their descriptions, MCP-equals-REST and line-scope tests, parity green; SPEC §3.13, §3.16 | `server/internal/report/`, `server/internal/mcp/reports_test.go`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `reports/03`, `agents/09` | `server/internal/report/deals_test.go`, `server/internal/mcp/reports_test.go` | 0.5–1 day |
| 5 | Chart components: `scale`, `BarList`, `ColumnChart`, `StatTile`, `ChartFrame` with the table alternative, tooltips, hatch patterns, `--chart-*` tokens in both themes | `web/src/ui/charts/` | `design-system/05` | `web/src/ui/charts/scale.test.ts`, `web/src/ui/charts/charts.test.tsx` | 1 day |
| 6 | The Reports page: routes and sidebar entry, tabs, filter bar in the URL, currency and kind picker, drill-through drawer, empty states, loading and errors, phone layout, `reports.json` in 12 locales; SPEC §5.1 rule | `web/src/features/reports/`, `web/src/app/`, `web/src/features/shell/`, `web/src/i18n/locales/`, `docs/SPEC.md` | `reports/04`, `reports/05` | `web/src/features/reports/Reports.test.tsx`, `web/src/features/reports/filters.test.ts`, `web/src/i18n/catalogues.test.ts` | 1–1.5 days |
| 7 | Playwright journey (figures equal the API, drill-through, keyboard, one-line member, axe and light/dark visual smoke) and the smoke check of the pipeline report | `web/e2e/reports.spec.ts`, `scripts/smoke.sh` | `reports/06`, `design-system/12` | `web/e2e/reports.spec.ts`, `scripts/smoke.sh` | 0.5 day |

## Q. Questions for the user

1. **Deals of different motions in one report: add SaaS ARR to consulting and generic values?**
   Options: (a) keep them apart: every money figure is per currency and per kind, "ARR" (SaaS) or
   "Contract value" (consulting fees, generic amounts), never added *(recommended: a yearly recurring
   figure and a one-off fee measure different things; a single pipeline is unaffected, since it has one
   motion)*, (b) add them per currency, as Pipedrive does, (c) split by motion type (three kinds).
2. **How is stage conversion counted?** Options: (a) the deals created in the period, each counted as
   having reached every stage up to the furthest it entered and a won deal as having passed them all,
   so the funnel never widens *(recommended: stable when deals skip stages, and how Pipedrive's
   conversion report reads)*, (b) the stage moves made in the period, whatever the deal's age (shows
   activity, but a stage can exceed 100%).
3. **Where do overdue and undated open deals go in the forecast?** Options: (a) apart, as "overdue"
   (expected close before today) and "no close date", in no month *(recommended: overdue deals are the
   ones to update, and leaving them in past months would make the forecast look met)*, (b) overdue deals
   counted in the current month, undated ones left out.
4. **A deal won, reopened and lost again: how does it count?** Options: (a) once, by its current status
   at its latest close *(recommended; crm-core keeps one `won_at`/`lost_at`)*, (b) every close counts in
   its own period (needs a close history in crm-core).
5. **Periods: calendar or fiscal, and the default?** Options: (a) calendar quarters and years, ISO
   weeks from Monday, default "this quarter" *(recommended)*, (b) a fiscal year start set per workspace,
   (c) default "last 30 days".
6. **Who sees reports?** Options: (a) every member and agent, for the lines they may see, including
   other owners' figures *(recommended: a small team shares one pipeline, and line access already
   bounds what each sees)*, (b) members see only their own deals' figures; owners and admins see all.
7. **Export?** Options: (a) none in v0.1.0: the REST answers, the MCP tools and the `query` tool take the
   data out *(recommended)*, (b) a CSV download of each report's table.

## Q-a. Answers

Wille Faler, 2026-12-14: build all of v0.1.0, proposals "accept with recommendations" (decision
`docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md`). Each question is answered with its recommended option, built, and listed in
`docs/assumptions/reports.md` for Wille to confirm or change by ticking.
1. (a) keep them apart: every money figure is per currency and per kind, "ARR" (SaaS) or "Contract value" (consulting fees, generic amounts), never added
2. (a) the deals created in the period, each counted as having reached every stage up to the furthest it entered and a won deal as having passed them all, so the funnel never widens
3. (a) apart, as "overdue" (expected close before today) and "no close date", in no month
4. (a) once, by its current status at its latest close
5. (a) calendar quarters and years, ISO weeks from Monday, default "this quarter"
6. (a) every member and agent, for the lines they may see, including other owners' figures
7. (a) none in v0.1.0: the REST answers, the MCP tools and the `query` tool take the data out

## Built
