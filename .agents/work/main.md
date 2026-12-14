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

foundation/01–08 committed (06 630b51c, 07 034581d, 08 80058fa). Task 09 failed verification in build run
wf_f026f61c-646 (a testutil test outside its paths set both modes): widened its owns to testutil and
auth, fixed that test, removed the base-domain fallback for self-hosting links (Origin, LinkOrigin.Validate,
regression case in TestLinkOriginValidate), linked spec markers to A46/A48/A53, settled A39 (confirmed,
moot after 09). Gate green. Next: review server-auth + server-core, commit 09, build 10, then `make
check`, `make smoke`, report. Pending Wille: whether to add a Playwright browser e2e task (11);
~55 assumptions open.

## In progress

- Review loop on server-auth, server-core for task 09 (uncommitted: config, auth/origins, testutil
  logs_test, SPEC, assumptions, task 09), then `discipline build commit foundation/09`.

## Goal of this branch

<!-- The roadmap item(s) from STATUS.md this branch delivers, with the proposal and the user's words. -->

## State

- **Done on this branch:** batches 0–3 answered (all recommendations, plus shared Caddy); spec draft committed (c446669); `discipline init` run; `.agents/profile.json`
  filled (12 locales, web-app/backend-service/public-api, AI lens on by override); `discipline lenses apply`
  shows all 11 lenses on.
- **Uncommitted:** whatever the running build loop has built.
- **Open questions (this branch only):** none.

## Assumptions to confirm

<!-- Each assumption built on this branch where nothing written settled the question: its item in
docs/assumptions/ (`discipline assumptions add`) and where the spec marks it "(assumed <date>, not
confirmed; docs/assumptions/<proposal>.md#aN)". Removed when it is settled. -->
