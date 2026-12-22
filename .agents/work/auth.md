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
docs/tasks/auth/01-06. Committed, not pushed (Daniel pushes): auth/01 472b690, auth/02 8200f51, auth/03 25eb487.
Build loop wf_78bb45a0-d7a runs auth/04 to 06 (maxTasks 3); resume it if it stopped. auth/04 built
and verified; first review pass done, commit refused (8 pairs left). Review loop wf_0de9c4fa-1fe runs
the rest (api-contract, cli, web-agents, web-crm, web-inbound, web-reports); then `discipline build
commit auth/04 --reviewed`, then the build loop for auth/05 and 06. A26-A31 listed. The review
loop's fixer edits auth/04's files meanwhile: leave them to it. auth/06 needs Daniel for the manual Cognito and Google check.
Fixer for api-contract#1/#2 done: membership.unblock's event and replay keep no reason; the reason's contract text matches the code.

Daniel answered A19/A20 (2026-12-22): he won't host other teams, but wants the mailbox proof built
since it is a simple email check ("if its a simple email check then do it"). = A20's option "confirm
by a one-time link sent to their email". To do once review loop wf_0de9c4fa-1fe is done (it may edit
docs/assumptions/): tick A20 (and A19 "Other: as A20"), /discipline:answers → decision + task auth/07
(depends on auth/04; auth/05's accept-invite page gets the button). Design: in oidc mode an invite to
an email that already has an account carries the token link again; "Accept with <provider>" starts
the flow with purpose accept_invite and the token; only that binds the identity to the existing user.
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
