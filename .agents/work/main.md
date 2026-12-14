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

foundation/01, 02 done and committed. A1–A7 processed (4 decisions; change tasks 08 config, 09 single-
workspace + CRM_PUBLIC_URL, 10 readiness logging; task 05's brief extended with the stdout mailer).
Next: commit these records, rerun `/discipline:build-loop` for 03–10, then the full gate and
`make smoke`; report to Wille. Open for Wille: A8–A11 (from task 02).

## In progress

- Build loop run wf_1ea038f1-341 building foundation/03–10. If the session died mid-run: `discipline tasks
  list`, inspect uncommitted changes, resume with Workflow resumeFromRunId wf_1ea038f1-341.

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
