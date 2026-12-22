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
fixes are committed after a green gate (129eb1e). Build loop wf_d4224942-d9b built auth/01 but
stopped: the gate needed three one-line changes outside its owns (main.go usage, mcp catalogue,
policy table). Applied (the builder's patch), owns of auth/01-04 widened to those files, auth/02's
brief notes empty line access for newcomers (R-2.3 needs relaxing) and the discovery spans.
The first verification failed on a web flake
(PersonDetail.test.tsx, findBy's 1 s under load): web/src/test/setup.ts now waits 5 s, with a
regression test, web/src/test/ added to auth/01's owns. auth/01 is built (verified 2026-12-22,
gate green; slow under load: ~75 min). Build loop wf_9e0f7e5c-8dc reviewed 8
units of auth/01 (13 findings fixed, gate green) but stopped at the commit: 8 more units were left
over (maxUnits 8), among them dependencies (supply-chain: go-oidc) and api-contract. Review loop
wf_e951e145-f7d reviewed them (2 fixed, 1 rejected); server-inbound and web-inbound contracts marked
by hand (covered, partial only for skipped CSS). Now: `discipline build commit auth/01 --reviewed`
(running, gate); then restart the build loop for auth/02. Both loops
leave .claude/review/run.json behind: delete it before the next run. Assumptions a1-a8 are in docs/assumptions/auth.md. A `discipline review plan` call writes the untracked lock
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
