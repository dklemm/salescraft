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

Foundation done and verified. Wille saw the app ("literally empty") and asked to build all of v0.1.0
with discipline, in a crisp & modern design, proposals accepted with recommendations (decisions
2026-12-14 "Build all of v0.1.0 now…" and "Visual direction: crisp and modern…"). Local preview stopped.
Five proposals in order: design-system (incl. Playwright `make e2e`), crm-core, inbound, agents, reports.
Next: when the five writers finish, review each proposal, accept (Q answered with recommendations, open
points as assumptions), create tasks with `discipline tasks new`, commit, run the build loop repeatedly
(8 tasks per run) until all are done; then gate, smoke, e2e, local preview on 8081 (recipe in
ENVIRONMENT.md) with demo data; report.

## In progress

- Five background agents writing docs/proposals/{design-system,crm-core,inbound,agents,reports}.md from
  the brief in the session scratchpad (proposal-brief.md). If the session died: check which files exist and
  are complete; rewrite missing ones.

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
