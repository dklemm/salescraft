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

- crm-core/01 committed. crm-core/02 built; it failed verification on the API breaking check (huma closes
  response schemas) and a web test fake. Fixed: response schemas published open (httpapi/openschemas.go,
  decision "API responses are open objects; requests stay closed"), one-time api/oasdiff-ignore.txt wired
  into `make lint-api` (empty it once pushed through CI), fakeApi fields, 10 builder assumptions filed
  (crm-core #a26–a35) and spec markers linked; task owns widened. Gate green; `tasks built --strict` ok.
  Now: review loop wf_9a6819b5-698 on its units, then `discipline build commit crm-core/02`, relaunch
  the build loop.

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
