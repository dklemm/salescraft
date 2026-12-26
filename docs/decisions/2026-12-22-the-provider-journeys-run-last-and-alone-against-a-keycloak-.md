---
title: The provider journeys run last and alone against a Keycloak the e2e stack makes its own certificate for
date: 2026-12-22
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth]                 # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]                # the docs/SPEC.md section(s)
tests: [web/e2e/oidc.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: auth/06                # where it came from: docs/proposals/auth.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task auth/06 adds browser journeys against Keycloak to `make e2e`. The suite has one workspace
(`CRM_SINGLE_WORKSPACE`), its journeys run in parallel in three browsers, and nothing is published or
bind-mounted. Switching that workspace to its provider ends every other password session and refuses
password sign-in (R-4.5.31, R-4.5.32), and crmd accepts only an `https` issuer.

## Decision

- `web/e2e/oidc.spec.ts` is one test, in steps, in a Playwright project of its own (`oidc`, Chromium)
  that depends on the `chromium`, `firefox` and `webkit` projects, which ignore it. It runs after every
  other journey, alone, and ends with the workspace back in password mode. Its owner's sessions are
  made with the password before the switch and go on through it (R-4.5.31).
- `deploy/compose.e2e.yml` adds Keycloak (the image the server's tests pin) at
  `https://keycloak.e2e.test:8443`, with a one-shot `keycloak-init` (the same image, for its `keytool`)
  that writes a self-signed certificate for that name and the realm `crm` into named volumes. crmd
  mounts the certificate's volume and trusts it through `SSL_CERT_DIR` (Go's standard variable, which
  keeps the system roots file), and runs with `CRM_OIDC_PRIVATE_ISSUERS=on`. The browser accepts the
  certificate (`ignoreHTTPSErrors` in the `oidc` project, carried into `newContext()`).
- The realm is written out in the overlay, the same users and clients as `realmDefinition` in
  `server/internal/testutil/keycloak.go`; only the realm `crm` (the server's second realm is for
  issuer checks the browser journeys don't make). One difference: `crm-confidential` accepts only
  crmd's callback, `http://crm.e2e.test:8080/v1/auth/oidc/callback`, so the journeys prove crmd sends
  the redirect URI Settings › Sign-in shows (providers such as Cognito and Google match it exactly).
  `server/internal/testutil/e2e_realm_test.go` checks the copy against `realmDefinition`, and
  `scripts/deploy_test.sh` the overlay's image (one YAML anchor for both services) against
  `testutil.KeycloakImage`.

## Alternatives turned down

- **A second workspace for the journeys:** self-hosting mode serves one workspace, and hosted mode
  would change every other journey's addresses.
- **`test.describe.configure({ mode: 'serial' })`:** orders tests within the file only; the other files
  would still run beside it and fail on refused passwords.
- **Plain HTTP for Keycloak:** crmd refuses an issuer and endpoints that are not `https` (R-4.5.19,
  R-4.5.24); loosening that for tests would test something else than ships.
- **The certificate made by `scripts/e2e.sh` with openssl and copied in:** the script is outside the
  task's paths, and copying files into containers before they start needs more steps than a one-shot
  service in the overlay.
- **`SSL_CERT_FILE`:** replaces the system roots instead of adding to them.
- **Creating the realm through Keycloak's admin API from the test:** the runner would need the admin's
  credentials, and the test would have to wait for and clean up the realm; an imported realm is there
  when Keycloak starts.
