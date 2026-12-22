---
branch: auth
started: 2026-12-22
who: Daniel                  # the person (and their sessions) working on this branch
roadmap:                     # the roadmap item from STATUS.md, with its proposal
owns: []                     # the directories this branch changes; others don't edit them meanwhile
---

# Work on `auth`

<!-- This branch's continuation point and state. The shared roadmap and open questions are in
.agents/STATUS.md; `discipline work --list` shows every branch's front matter (who, roadmap, owns).
Update the continuation point after every step. When the
branch is merged: move what was done to HISTORY.md, anything still open to STATUS.md, then delete
this file. Budget: 80 lines. -->

## Continuation point (start here)

<!-- The next concrete step, precise enough that a fresh session can start on it without asking. -->
docs/proposals/auth.md accepted by Daniel with its recommendations (2026-12-22); decision
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md; six tasks
in docs/tasks/auth/ (01 to 06, a chain, all ready). Build loop wf_661e191a-cfc (2026-12-22) built
nothing: it first reviewed managed-postgres/01 (all lenses covered on server-store, server-agents,
server-core; 3 low findings fixed, delta clean) but did not record the 26 pairs, so its commit was
refused; and managed-postgres's work file `owns` overlaps auth/01. Unblocking: the 26 pairs are marked
(managed-postgres/01 done) and managed-postgres's `owns` is released (b78502e on that branch). The 3
fixes are committed after a green gate. Next: restart the build loop (maxTasks 6) on auth. A `discipline review plan` call writes the untracked lock
.claude/review/run.json: a leftover one makes the build plan say "the review loop is working on" units. auth/06 needs Daniel for the manual Cognito and Google check: build the rest
and leave that open. docs/ is not in the tasks' `owns` (main's work file owns it), as for
managed-postgres/01: change the spec anyway and note it.

## In progress

<!-- The step being worked on now and the files it touches: written before the step starts, set back to
"nothing" when it is done. A session that finds a step here knows the last one stopped in the middle
of it, and checks those files for half-done edits before going on. -->
- nothing

## Goal of this branch

Sign-in through an external identity provider (Cognito or general auth). Asked by Daniel,
2026-12-22. Proposal: docs/proposals/auth.md.

## State

- **Done on this branch:** the proposal, accepted; its decision and six tasks.
- **Uncommitted:** .agents/work/managed-postgres.md (that branch's handover edits, carried over
  when this branch was made; they belong on `managed-postgres`).
- **Open questions (this branch only):**

## Assumptions to confirm

<!-- Each assumption built on this branch where nothing written settled the question: its item in
docs/assumptions/ (`discipline assumptions add`) and where the spec marks it "(assumed <date>, not
confirmed; docs/assumptions/<proposal>.md#aN)". Removed when it is settled. -->
