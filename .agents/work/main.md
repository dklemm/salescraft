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

v0.1.0 is built (all 73 tasks committed, last 74e61ba; backup fix 1b41a1c). Gate green, smoke 21/21,
preview on 8081 refreshed (crm-local, socat to the crmd container's 10.89.0.x address; ENVIRONMENT.md).
Waiting for Wille: tick assumptions (agents A74–A86 first), look at the preview, push. After his push:
remove the api/oasdiff-ignore.txt entries. Then process his answers (`/discipline:answers`), which turn
changes into tasks, and run the build loop on them.

## In progress

- Board drag crash fix committed (see git log "board"); next: `make image`, `up -d` the preview
  (crm-local, socat to the crmd IP), tear down the crm-repro copy (`compose -p crm-repro down -v`).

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
