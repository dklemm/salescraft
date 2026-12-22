---
title: 'Browser journeys against Keycloak, provider setup docs, manual Cognito and Google check'
proposal: docs/proposals/auth.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/e2e/, deploy/, README.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/05]        # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §4.6, docs/SPEC.md §7] # the docs/SPEC.md section(s)
acceptance: [web/e2e/oidc.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Build step 6 of docs/proposals/auth.md (§5 browser journeys and manual check; §3.4 docs).

- **e2e stack:** add Keycloak (pinned by digest, the realm of task 02) to `deploy/compose.e2e.yml`.
- **Journeys** (`web/e2e/oidc.spec.ts`): an owner sets up the provider, checks it (test sign-in) and
  switches to `oidc`; a newcomer signs in and sees no lines; an admin gives them a line; removing a
  member blocks them, letting them back in works; switching back to `password`.
- **`deploy/README.md`:** "Sign in with an OIDC provider": the redirect URI, the settings, allowed
  domains, and the way back (`crmd admin sign-in-mode`); notes for Cognito (app client, verified
  email, federated attribute mapping), Google (allowed domains), Entra ID (`xms_edov`), Keycloak —
  only what the tests or the manual check confirmed. `deploy/compose.yml` and `.env.example` carry
  `CRM_OIDC_PRIVATE_ISSUERS`. README.md lists the feature.
- **docs/SPEC.md §7:** "SSO/OIDC" leaves "Later".
- **Manual check:** a Cognito user pool and Google (with an allowed domain) against a local instance;
  record each with its date in docs/proposals/auth.md "Built". This needs Daniel (credentials at the
  providers): if no person is available, build everything else and leave the check as an open item in
  the work file; the proposal is not marked built until it is done.

Rests on docs/proposals/auth.md (accepted 2026-12-22 with its recommendations) and
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md.
Update docs/SPEC.md for what this task builds (the sections in `spec:`), marking every choice the spec
and the proposal leave open as an assumption (`discipline assumptions add`). docs/ is not in `owns`
(as for managed-postgres/01: `main`'s work file owns it); this branch lives in the fork, so change it
anyway and say so under "Built".

Done: the tests below pass, and the gate.

## Tests

- `web/e2e/oidc.spec.ts` in `make e2e`.
- The (verify) marks of docs/proposals/auth.md §2 checked against the providers' documentation, and the
  outcome recorded in "Built".

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
