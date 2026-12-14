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

foundation/01–04 committed (03 4a915e2, 04 cafd480). Build loop run wf_1ea038f1-341 is on 05 (auth:
built, under review, uncommitted in server/ and docs/); 06, 07, 08–10 still to build. Next: let the run
finish, then the full gate and `make smoke`, update HISTORY/STATUS, report to Wille (ETA ~20:30–21:00).
Open for Wille: 34 assumptions (foundation A8–A40, general A1); flag A17/A18 (secrets in event log and
idempotency store) and A39 (moot once task 09 lands).

## In progress

- Getting foundation/05 committed. Reviews wf_0802f7e1-fc8 and wf_6084d35f-157 fixed 15 findings, but
  server-tenancy-auth (~12k lines) stayed unmarked: one reviewer could not read every changed file. Split
  it in .claude/review/units.json into server-store (store, migrations) and server-auth (auth); reviewing
  both now (wf_bd1d1983-9f3). Then `make check`, `discipline build commit foundation/05`, relaunch the
  build loop for 06–10.

## Goal of this branch

<!-- The roadmap item(s) from STATUS.md this branch delivers, with the proposal and the user's words. -->

## State

- **Done on this branch:** batches 0–3 answered (all recommendations, plus shared Caddy); spec draft committed (c446669); `discipline init` run; `.agents/profile.json`
  filled (12 locales, web-app/backend-service/public-api, AI lens on by override); `discipline lenses apply`
  shows all 11 lenses on.
- **Uncommitted:** task 05's work (build loop owns it until it commits).
- **Open questions (this branch only):** none.

## Assumptions to confirm

<!-- Each assumption built on this branch where nothing written settled the question: its item in
docs/assumptions/ (`discipline assumptions add`) and where the spec marks it "(assumed <date>, not
confirmed; docs/assumptions/<proposal>.md#aN)". Removed when it is settled. -->
