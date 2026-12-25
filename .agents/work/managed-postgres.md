---
branch: managed-postgres
started: 2026-12-20
who: Daniel Klemm            # the person (and their sessions) working on this branch
roadmap: managed Postgres (docs/proposals/managed-postgres.md) # the roadmap item from STATUS.md, with its proposal
owns: []                     # the directories this branch changes; others don't edit them meanwhile
---

# Work on `managed-postgres`

<!-- This branch's continuation point and state. The shared roadmap and open questions are in
.agents/STATUS.md; `discipline work --list` shows every branch's front matter (who, roadmap, owns).
Update the continuation point after every step. When the
branch is merged: move what was done to HISTORY.md, anything still open to STATUS.md, then delete
this file. Budget: 80 lines. -->

## Continuation point (start here)

Fork dklemm/salescraft, branch `managed-postgres`. Task managed-postgres/01 is committed: a4eaeea
(2026-12-22, `discipline build commit`, Verified: gate, e2e 208), not pushed: Daniel pushes. The
commit also holds the gate fixes the task needed (scripts/ for macOS sed and tar; web/src/test/setup.ts
runs animation frames inside act, a Radix toast flake). Review loop wf_58dd48f4-88d (2026-12-22): 6
fixed, 2 rejected, assumption a3 built; server-store, server-core, server-agents stay stale (partial
diff reviews), infra and public-docs current. Next: Daniel's next feature on a new branch off this
one, starting with a proposal. Not merging upstream for now; if offered later: Wille accepts the
proposal, answers docs/assumptions/managed-postgres.md (a1-a3), and `main`'s work file releases
`docs` (the task changed docs/SPEC.md and README.md outside its `owns`).

Environment, learned 2026-12-21/22: run the gate and `discipline` commands through `mise exec --`
(a non-interactive shell has no mise tools); `discipline build commit` reruns the full gate unless
`discipline gate` passed on the same code (it ignores a plain `make check`); mise can rewrite
mise.lock while agents run tools: check `git status` before committing. The discipline plugin is
installed for this project (0.8.1; the Makefile pins 0.6.0 for the gate). `discipline work --list`
said this branch no longer exists while it had no commits: ignore. `.claude/review/gate.jsonl` is
the local gate cache, untracked.

Process preference (Daniel, 2026-12-22): the full review loop felt too heavy for a small change.
Lighter option offered, not yet chosen: `make check-static` while iterating, `make check` before each
commit, a review loop once per feature with lenses security, behaviour, tests, simplicity.

## In progress

- nothing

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
