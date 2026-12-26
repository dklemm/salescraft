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
docs/proposals/auth.md is built (2026-12-25): every task committed (auth/01-07, auth/09), the Cognito
check recorded in its "Built" section (Google not checked, Daniel's call), and the branch pushed to
origin/auth. Pull request #2 is merged into the fork's main (f76645d, 2026-12-26). Daniel, 2026-12-26: no
plan to merge upstream; dklemm/salescraft builds and publishes on its own. CI's gate failed on the
Python entry of mise.lock (fixed; lesson in .agents/WORKING.md). Next: Actions running on the fork, a
green `check` on main, then a version tag, which publishes ghcr.io/dklemm/salescraft (release.yml).
(`gh` defaults to chaordic-io here: pass `-R dklemm/salescraft`.)

The try.sh bug of 2026-12-23 is fixed (2026-12-25): it refuses to start when the demo database exists without deploy/try.env, and `down` removes the project's containers, volume and network without it; scripts/try_test.sh (in make test-deploy) pins both with a fake docker. Committed after the shell lint and test-deploy only, at Daniel's request; the next full gate covers it.

Open with Daniel:
- docs/proposals/oidc-setup.md (2026-12-23): sign-in set up from the environment in self-hosting mode (Fargate), owner-only provider settings, links need the same email, every owner linked before the switch. Daniel, 2026-12-25: leave it as a proposal for now; don't build it.
- The staff pool's app client `salescraft-local` (7dovlhk81qm01nrgetp9m7po8k, made by CLI for the manual check; open item in the workspace repo 2b0f7ea) stays until SalesCraft has a deployed URL and a client in platform-infra; then delete it (ask first).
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
