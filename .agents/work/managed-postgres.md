---
branch: managed-postgres
started: 2026-12-20
who: Daniel Klemm            # the person (and their sessions) working on this branch
roadmap: managed Postgres (docs/proposals/managed-postgres.md) # the roadmap item from STATUS.md, with its proposal
owns: ["server/internal/config", "server/internal/store", "server/migrations", "server/internal/app", "server/internal/mcp", "server/cmd/crmd", "server/internal/testutil", "deploy"] # the directories this branch changes; others don't edit them meanwhile
---

# Work on `managed-postgres`

<!-- This branch's continuation point and state. The shared roadmap and open questions are in
.agents/STATUS.md; `discipline work --list` shows every branch's front matter (who, roadmap, owns).
Update the continuation point after every step. When the
branch is merged: move what was done to HISTORY.md, anything still open to STATUS.md, then delete
this file. Budget: 80 lines. -->

## Continuation point (start here)

Fork dklemm/salescraft, branch `managed-postgres`, not pushed, nothing committed. Task
managed-postgres/01 is built (`discipline tasks built`, full gate green on macOS 2026-12-20, e2e 208
passed). Also in the tree, found by the gate on macOS: scripts/deploy_test.sh (two self-tests used GNU
sed's `0,/re/`) and scripts/e2e.sh (macOS tar added `._` files and a pax header). Next (Daniel's
go-ahead given 2026-12-21): `/discipline:review-loop` with units server-store, server-core,
server-agents, infra, public-docs, then `make check`, then `discipline build commit` (one commit, the
macOS script fixes included). Daniel pushes. Only those five units: the other stale pairs
(dependencies, contracts on server-auth/server-inbound/web-inbound, cli) predate this branch.
`.claude/review/trees.jsonl` has two lines from a dry-run `discipline review plan` (base trees of
infra and public-docs): bookkeeping, keep them. The discipline plugin was installed for this project
on 2026-12-21 (0.8.1; the Makefile pins 0.6.0 for the gate: if `make discipline-check` disagrees,
look there first). After the commit: a new branch off this one for Daniel's next feature, starting
with a proposal. Not merging upstream for now; if offered later: Wille accepts the proposal, answers
docs/assumptions/managed-postgres.md (2), and `main`'s work file releases `docs` (the task changed
docs/SPEC.md and README.md outside its `owns`).

## In progress

- Review loop (2026-12-21) over server-store, server-core, server-agents, infra, public-docs: its
  fixer may edit files in those units; it writes .claude/review/ (ledger, history, runs, trees) and
  docs/assumptions/. Run wf_58dd48f4-88d finished 2026-12-22: 6 fixed (serve test, help text,
  MountCRM filters `query` instead of three-layer plumbing, README refusal only on a fresh database,
  sslmode verify-full, a stale decision line), 2 rejected, 1 assumed (server-store#1: with the tool
  off migration 28 skips only the session-function reason). infra and public-docs marked;
  server-store, server-core, server-agents stay stale (partial: diff reviews, unchanged files only
  grepped). `make check` (run through `mise exec`: a non-interactive shell has no mise tools) failed
  on one flaky web test: Outreach.test.tsx "shows an agent's draft…" got React's act() warning from
  Radix's ToastAnnounce, which sets state two animation frames after a toast opens; passes alone,
  fails under full-suite load. Fixed (uncommitted): web/src/test/setup.ts runs every animation-frame
  callback inside act; regression test web/src/test/setup.test.tsx (fails without the fix); web suite
  1920 passed, lint/tsc/prettier clean. `make check` then passed on the whole tree (2026-12-22, e2e
  208). Daniel chose by the book: web/src/test/ added to the task's owns (as scripts/ was), one
  commit via `mise exec -- discipline build commit managed-postgres/01`, which reruns the gate (its
  cache only knows `discipline gate` runs). Now: that commit running. `discipline work --list` wrongly says this branch no longer exists (no
  commits of its own yet): ignore. A stray mise.lock rewrite
  (mise bumped Python checksums during review) was reverted 2026-12-22: not part of this change.

## Goal of this branch

Run on a Postgres without a superuser (docs/proposals/managed-postgres.md). Daniel, 2026-12-20: "could
we use supabase? I don't want to have another project. I need to keep hosting costs low".

## State

- **Done on this branch:**
- **Uncommitted:**
- **Open questions (this branch only):**
- **Considered, not built:** making the query tool safe without a superuser (scope the analytics
  views from an uncommitted scope row instead of session settings, plus a server-side deadline).
  Daniel, 2026-12-21: keep it off/configurable for now. A proposal of its own if ever wanted.

## Assumptions to confirm

<!-- Each assumption built on this branch where nothing written settled the question: its item in
docs/assumptions/ (`discipline assumptions add`) and where the spec marks it "(assumed <date>, not
confirmed; docs/assumptions/<proposal>.md#aN)". Removed when it is settled. -->
