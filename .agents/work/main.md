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

**The fork dklemm/salescraft (Daniel, 2026-12-26):** no plan to merge upstream; it builds and publishes on its
own. managed-postgres (#1) and auth (#2) are merged (f76645d). CI runs on the fork; `check` was green
on fb3667b. v0.1.0 was tagged there (2026-12-26) but its release run failed and published nothing: the test
Keycloak's wait was cut off at 60 seconds (fixed and committed, full gate green:
testutil/keycloak.go, waitForKeycloak). Next: Daniel
approves the push of that fix, `check` green, and Daniel says whether v0.1.0 moves to it or v0.1.1 is
tagged; the tag publishes ghcr.io/dklemm/salescraft (release.yml).
The rest of this section is Wille's, from before the fork's merges.

v0.1.0 is built (all 73 tasks committed, last 74e61ba; backup fix 1b41a1c; board drag crash Wille hit fixed 4f686e5; filter-bar alignment d010c30; report tiles 54b90f4; preview runs 54b90f4). Gate green, smoke 21/21,
preview on 8081 refreshed (crm-local, socat to the crmd container's 10.89.0.x address; ENVIRONMENT.md).
Licence settled 2026-12-18: MIT, fully open source, copyright Chaordic GmbH (Swiss). Product name settled 2026-12-19: SalesCraft (Wille;
Swissreg clear; decision 2026-12-19-the-product-is-called-salescraft.md), renamed and committed; technical
names (crmd, CRM_*) keep "crm". Preview on 8081 runs 70bc6e6 (socat to 10.89.0.40). Release-ready repo committed (README, try.sh, release.yml, CONTRIBUTING, SECURITY). Waiting for Wille: tick assumptions (agents A74–A86 first), look at the preview, push. After his push:
remove the api/oasdiff-ignore.txt entries. Then process his answers (`/discipline:answers`), which turn
changes into tasks, and run the build loop on them.

## In progress

nothing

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
