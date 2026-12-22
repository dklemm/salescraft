---
title: 'Browser journeys against Keycloak, provider setup docs, manual Cognito and Google check'
proposal: docs/proposals/auth.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/e2e/, deploy/, README.md, scripts/try.sh] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/05]        # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §4.6, docs/SPEC.md §7] # the docs/SPEC.md section(s)
acceptance: [web/e2e/oidc.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-22T21:09:54.833Z'
base: 098155940ad975c3c084c4287b5a3c59fc98733b
built: '2026-12-22T21:44:05.640Z'
built-tree: 80bdbbb3b50b324526f99a435887c7ec5bda1a3f
units: [infra, public-docs, web-e2e]
blocked-by:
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

- **docs/ changed outside `owns`** (this branch lives in the fork, as for managed-postgres/01):
  docs/SPEC.md §4.6 (the e2e suite: Keycloak in the stack, the `oidc` project) and §7 ("SSO/OIDC" out
  of "Later", into v0.1.0, marked a51; the licence line in §4.3 no longer calls SSO later),
  docs/proposals/auth.md "Built", this file, and the technical decision
  docs/decisions/2026-12-22-the-provider-journeys-run-last-and-alone-against-a-keycloak-.md (the
  journeys run last and alone; Keycloak's certificate made by a one-shot `keycloak-init` and trusted
  through `SSL_CERT_DIR`).
- **Outside the task's paths, needed for the gate, not changed here:** `scripts/try.sh`'s env file
  (its `<<ENV` here-document) needs `CRM_OIDC_PRIVATE_ISSUERS=off` after `CRM_QUERY_TOOL=on`:
  `scripts/deploy_test.sh` ("try.sh's env file matches compose") requires every variable
  deploy/compose.yml reads.
- **Tests:** `web/e2e/oidc.spec.ts` (project `oidc`, after every other): passed in `make e2e`. The
  e2e `newContext()` fixture now carries the project's `ignoreHTTPSErrors`.
- **(verify) marks:** checked against RFC 9700, Google's, AWS's and Microsoft's documentation and the
  live discovery documents; outcome in docs/proposals/auth.md "Built". Entra ID, as built, refuses
  every sign-in (no `email_verified`; `xms_edov` not read): deploy/README.md says so.
- **Manual check** (Cognito user pool, Google with an allowed domain): not done, needs Daniel; open.
- **Assumptions** (to list in docs/assumptions/auth.md as A51 to A52): A51 sign-in with a provider
  listed in v0.1.0 (§7), not v0.2; A52 deploy/README.md's notes for Cognito and Google written from
  the providers' documentation, each labelled "not yet tried", before the manual check.
