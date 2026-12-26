---
title: 'Sign-in is per workspace either passwords or one OIDC provider, which decides who gets in'
date: 2026-12-22
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Daniel Klemm]       # who decided (names or roles); empty when an agent decided alone
area: [auth, tenancy]        # one or two of the spec's areas, e.g. invoicing
spec: ["2", "4.5", "7"]      # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: docs/proposals/auth.md # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Daniel Klemm asked for sign-in through "cognito or general auth", chose any OIDC provider, and on the
first draft (passwords and provider side by side, members and invitees only) set the scope: "I want to
replace the internal auth, so who can sign-in is determined by the provider. well not replace but one
or the other." He then accepted docs/proposals/auth.md with its recommendations.

## Decision

1. Each workspace has a sign-in mode: `password` (today's sign-in, the default) or `oidc`. Never both:
   in `oidc` mode password sign-in, setting and resetting a password, and accepting an invite with a
   password are refused.
2. Any OpenID Connect provider (Cognito, Google, Entra ID, Okta, Keycloak, ...), one per workspace, set
   up by its owners and admins; only owners switch the mode, and only after signing in with the
   provider once. The operator can switch a workspace back to `password` from the command line.
3. In `oidc` mode the provider decides who gets in: anyone it authenticates with a verified email (and,
   when the workspace lists allowed email domains, one in them) can sign in. Someone the CRM doesn't
   know joins as a member with the newcomer line access set in settings (default: no lines), or with
   the role and access of an open invite for their email.
4. Removing a member in `oidc` mode blocks them in the workspace until an admin lets them back in (or
   invites them again).
5. Roles are set in the CRM, not read from the provider's groups.
6. A provider sign-in lasts 24 hours; signing out ends the CRM session only.
7. An issuer on a private network is refused unless the operator sets `CRM_OIDC_PRIVATE_ISSUERS=on`.
8. TOTP for password sign-ins is not built; teams that want MFA use a provider.

## Alternatives turned down

- **Passwords and provider side by side, members and invitees only** (the first draft): two ways in
  means removing someone twice; Daniel wants the provider to decide.
- **Replacing passwords for the whole instance:** "well not replace": workspaces without a provider
  still need them.
- **Cognito only:** turned down for any OIDC provider; SalesCraft is open source and self-hosted.
- **Newcomers wait for approval, or see all lines:** the first makes people the provider already
  approved wait; the second shows every deal to everyone the provider admits.
- **Allowed domains required, or none:** required is a no-op for closed pools; none lets any Google
  account in with a public issuer.
- **Removal only at the provider:** a removed member would rejoin on their next sign-in.
- **Roles from provider groups:** an enterprise need (non-goal), and the CRM's role commands would stop
  working.
- **30-day sessions like passwords:** someone removed at the provider would keep working for a month.
- **Several providers per workspace, RP-initiated logout, providers set instance-wide by the operator:**
  see docs/proposals/auth.md §Q6–Q8.
