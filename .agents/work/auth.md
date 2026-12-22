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
docs/proposals/auth.md accepted with its recommendations (2026-12-22); decision
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md; tasks
docs/tasks/auth/01-06. Committed, not pushed (Daniel pushes): auth/01 472b690, auth/02 8200f51.
Build loop wf_63ca4aaa-187 built auth/03, its verifier failed on `go: command not found` again;
.claude/review/project.json's gate is now `mise exec -- make check` (child shells find mise, not go).
(074a377). auth/03 built (gate green with go off the PATH; its base tree d29b15d folds in that
change). Review: wf_8ea98599-9e2 did the 8 server/api/cli units (11 fixed, 2 rejected); wf_adeb2d1f-857 did the 6 web units (1 assumed: the reset pages send to sign-in in oidc mode); all 132 pairs current. Now committing (web,
web-agents, web-crm, web-inbound, web-reports, web-ui), then `discipline build commit auth/03
--reviewed`, then the build loop for auth/04 to 06. auth/06 needs Daniel for the manual Cognito and Google check.

Open with Daniel: A19/A20 (docs/assumptions/auth.md), a provider linking an existing user of another
workspace by email. Built: only with membership or an open invite here. Recommended: mailbox proof
(accept the invite by email first). Other options: keep as built, or never match such users.
Open review finding (low): a second tab joining by email is refused instead of signed in.

How this loop goes wrong here, and what to do:
- A task changing more than 8 units is reviewed only partly, and its commit is refused: run
  /discipline:review-loop with `units` set to the rest, then `discipline build commit <id> --reviewed`.
- A unit reviewed with every lens covered but "partial" (skipped files the lens doesn't read): mark it
  (`discipline review plan --unit <u>`, then `discipline review mark <u>:<lens> ...`, zsh word-splits
  only literal lists).
- Both loops, and any `discipline review plan`, leave .claude/review/run.json, which makes the build
  plan say "the review loop is working on" units: delete it (and snapshot.index) before a run.
- A verifier that ran make without mise failed with `go: command not found`: the gate command is now
  `mise exec -- make check` (2026-12-22); if it comes back, verify with `mise exec -- discipline
  tasks built <id> --strict`.
- docs/ is not in the tasks' `owns` (main's work file owns it); the tasks change the spec anyway.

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
