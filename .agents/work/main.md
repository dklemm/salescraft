---
branch: main
started: 2026-12-14
who: Wille Faler              # the person (and their sessions) working on this branch
roadmap: v0.1.0 foundation     # the roadmap item from STATUS.md, with its proposal
owns: [".agents", ".claude", "docs", "CLAUDE.md"]  # the directories this branch changes; others don't edit them meanwhile
---

# Work on `main`

<!-- This branch's continuation point and state. The shared roadmap and open questions are in
.agents/STATUS.md; `discipline work --list` shows every branch's front matter (who, roadmap, owns).
Update the continuation point after every step. When the
branch is merged: move what was done to HISTORY.md, anything still open to STATUS.md, then delete
this file. Budget: 80 lines. -->

## Continuation point (start here)

v0.1.0 proposals accepted 2026-12-14 with recommendations (decision "Build all of v0.1.0 now…"): 55 tasks
in docs/tasks/{design-system,crm-core,inbound,agents,reports}/, 51 assumptions listed for Wille. Review units
split by area (server-crm, server-inbound, server-agents; web-ui, web-i18n, web-crm, web-inbound, web-agents,
web-reports, web-e2e) so no unit gets too big to review. Next: run `/discipline:build-loop` repeatedly (8
tasks per run) until nothing is ready; after each run fix failures (widen owns, add tests), commit, relaunch.
At the end: `make check`, `make smoke`, `make e2e`, local preview on 8081 with `crmd admin seed-demo`
(recipe in ENVIRONMENT.md), report to Wille.

## In progress

- reports/06 committed by the build loop (f5eef44). reports/07 stopped on axe label-content-name-mismatch; fixed by hand (owns widened to web/src/ui/charts/, web/src/features/reports/, web/src/i18n/locales/): selectable BarList rows named by their visible text and described by their values; RowDeals named 'Show deals: <row>' (showDealsOf in 12 locales); SPEC 'Charts' rule; unit tests updated citing it. First gate: 6 e2e failures (reports.spec's bar() locator used the old 'Label: ' names; axe now passes); fixed bar() to the visible-text name and the values check to toHaveAccessibleDescription. Gate rc=0 (202 e2e passed); `tasks built reports/07 --strict` passed. Review loop wf_e9718c0e-836 done (3 low findings fixed, 30 marks recorded). Gate rc=0 (1906 unit, 202 e2e). reports/07 COMMITTED 74e61ba: all v0.1.0 tasks built. Wrap-up: smoke passed (21 steps); backup 'connection reset' root-caused (pg_restore --list exits before reading all stdin) and fixed in scripts/backup.sh (pg_restore --file=/dev/null reads the whole dump), smoke fails on backup stderr, decision amended; smoke rerun clean; STATUS item removed; uncommitted, full gate running (scratchpad check.rc); if rc=0 commit (backup.sh, smoke.sh, decision, STATUS, work file), then then preview refresh, HISTORY/STATUS, report to Wille. Old note: `discipline build commit reports/07` (then commit any test files left out), then wrap-up (smoke + backup 'connection reset' root cause, preview refresh, HISTORY/STATUS, report to Wille). Earlier: reports/04 7253bd6; uncaptured server test failure in its loop gate: STATUS follow-up. Note: zsh does not word-split $VAR; build `discipline review mark` pairs as an array. For Wille: agents A74-A86 (OAuth) to tick. New follow-up task agents/14 (proposals list reads only size+summary in SQL). agents/10 stopped on blocking A71 (policy.go + mcp/): settled by the agent (same decision, amended), owns widened, ready. For the preview refresh and Wille: existing deployments must rerun db-init before migration 28 (`docker compose up -d` does it). A57's text says migration 28 revokes session functions; db-init does (a59). Note for Wille: existing deployments (and the 8081 preview) must rerun db-init before migration 28 (`docker compose up -d` does it). A57's text says migration 28 revokes session functions; db-init does (a59). agents/08 stopped on blocking A57 (crm_query role needs testutil/ and deploy/): settled by the agent (same decision, amended), owns widened, back to ready. agents/11 brief: audit-trail view reads the history query (left from agents/07). agents/05 stopped on blocking A36 (owns app/): settled by the agent like A17/A18 (same decision, amended), owns widened to app/ and demo/, back to ready. agents/05 brief notes the outreach->contact import direction. Always read the gate's rc (scratchpad check.rc), never the log tail. New task agents/13 (proposals.list leaves out the input; every adapter through the policy layer), left from agents/03. agents/03 brief: remove agents/02's app.autonomyRunner stopgap once PolicyChecks is the default (owns main.go). Decisions today: tasks that add queries own command/policy.go (settles agents#a17, #a18); the e2e guard ignores WebKit's unused-preload hint for /assets/ chunks. For Wille: reports#a9 superseded (now 503 report_timeout). For Wille: inbound#a43, #a44 superseded by inbound/13. New task inbound/14 (required custom fields shown missing; GET /v1/activities lead filter), left from inbound/13. For Wille: inbound#a43, #a44 superseded by inbound/13 (still open). Recurring: `discipline build commit` leaves out new test files outside owns -> check, then commit them separately with Task/Proposal trailers.
- Build loop over the v0.1.0 tasks (done: crm-core/*, design-system/*, inbound/*, agents/*, reports/01-05,
  reports/01, 05). Preview on 8081 (crm-local). e2e flake fixed: runner without IPv6 (Chromium
  ERR_NETWORK_CHANGED during IPv6 DAD, decision); e2e output now ends with Playwright's summary (a
  declared CSP log line printed after a Playwright failure had been misread as the cause). If the session
  died: `discipline tasks list`, inspect uncommitted changes, relaunch `/discipline:build-loop`. Recurring
  stops and fixes: commit refused for an unreviewed unit -> retry, else rerun the review on it; a task
  stuck 'built (review pending)' while its unit is clean -> `discipline review requeue --unit U --lens L`
  for its lenses, rerun the review; files outside the task -> widen its owns (or repoint an acceptance
  entry of another task); `tasks built --strict` sees other commits' files -> base to HEAD, delete
  .claude/review/snapshot.index; a question marked blocking that is only technical -> settle it as the
  agent with a decision. Commit only after `make check` exits 0 (check rc, never chain). Only one
  `make e2e` / `make check` at a time.

## Goal of this branch

<!-- The roadmap item(s) from STATUS.md this branch delivers, with the proposal and the user's words. -->

## State

- **Done on this branch:** batches 0–3 answered (all recommendations, plus shared Caddy); spec draft committed (c446669); `discipline init` run; `.agents/profile.json`
  filled (12 locales, web-app/backend-service/public-api, AI lens on by override); `discipline lenses apply`
  shows all 11 lenses on.
- **Uncommitted:** nothing.
- **Open questions (this branch only):** none.

## Assumptions to confirm

<!-- Each assumption built on this branch where nothing written settled the question: its item in
docs/assumptions/ (`discipline assumptions add`) and where the spec marks it "(assumed <date>, not
confirmed; docs/assumptions/<proposal>.md#aN)". Removed when it is settled. -->
