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

- Build loop over the v0.1.0 tasks (committed: crm-core/01–14, design-system/01–12; crm-core proposal
  done). `make check` now includes `make e2e` (decision 2026-12-15). Local preview RUNNING for Wille on 8081
  (compose project crm-local, image crm:dev of 1e3b6dd, env in the scratchpad, socat to 10.89.0.2:8080,
  `make demo` seeded). Build loop relaunched. If the session died:
  `discipline tasks list`, inspect uncommitted changes, relaunch. Recurring stops and fixes: commit
  refused for an unreviewed unit -> retry, else rerun the review on it; files outside the task -> widen
  its owns; `tasks built --strict` sees other commits' files -> move the base to HEAD, delete
  .claude/review/snapshot.index; bare spec markers -> link them.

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
