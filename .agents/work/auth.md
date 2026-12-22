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
docs/tasks/auth/01-06. Committed, not pushed (Daniel pushes): auth/01 472b690, auth/02 8200f51, auth/03 25eb487, auth/04 21a7159.
auth/07 committed as 20e029a, auth/05 as ed8d63c (gates green). auth/06 is built and verified (full gate green, after scripts/try.sh got CRM_OIDC_PRIVATE_ISSUERS; scripts/try.sh is in its owns). Build loop wf_0ddb676f-e9d reviews (infra, public-docs, web-e2e) and commits it; resume it if it stopped. Daniel accepted xms_edov for Entra ID: decision docs/decisions/2026-12-22-an-id-token-without-email-verified-counts-its-email-as-verif.md and task auth/09 (depends on auth/06, owns server/internal/oidc/ and deploy/README.md), both uncommitted; the build loop builds auth/09 after auth/06 is committed (commit the decision and task first, on their own).

Open with Daniel:
- The manual check of auth/06 against a Cognito user pool and Google (with an allowed domain) needs his credentials. docs/proposals/auth.md stays unbuilt until both are recorded there with dates.
- Whether to update the discipline plugin (marketplace copy 0.8.1, dated 2026-12-17) and run /discipline:retro.

A19/A20 settled (Daniel, 2026-12-22): an existing user of another workspace is linked only through
the invite's one-time link (decision docs/decisions/2026-12-22-an-existing-user-of-another-workspace-
is-linked-by-a-provide.md, spec R-4.5.27). Task auth/07 builds it (after auth/04, before auth/05);
auth/08 dropped as its duplicate.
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
