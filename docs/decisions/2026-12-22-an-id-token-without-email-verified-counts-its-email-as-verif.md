---
title: An ID token without email_verified counts its email as verified when xms_edov is true (Microsoft Entra ID)
date: 2026-12-22
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Daniel Klemm]       # who decided (names or roles); empty when an agent decided alone
area: [auth]                 # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.5]     # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: docs/proposals/auth.md # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building auth/06 showed that Microsoft Entra ID, used directly as a workspace's provider, refuses every
sign-in. Its ID tokens carry no `email_verified` claim, and the CRM trusts an email only when the token
marks it verified (R-4.5.25, against the "nOAuth" takeover). Entra ID's optional claim `xms_edov`
("email domain owner verified") says whether the email's domain is verified by its owner. Daniel
accepted the recommendation to count it, for Entra ID.

## Decision

An ID token's email counts as verified when `email_verified` is `true` (or `"true"`, a11), or when the
token has no `email_verified` claim at all and `xms_edov` is `true` (or `"true"`). An `email_verified`
of `false` wins: `xms_edov` never overrides it. The rule is read from the claims, not from the issuer:
only Entra ID issues `xms_edov`, and a provider that wanted to lie could already send
`email_verified: true`, so checking the issuer would add a special case without adding safety.

`deploy/README.md` says how to set Entra ID up: an app registration with the redirect URI, the issuer
`https://login.microsoftonline.com/<tenant id>/v2.0`, and the optional ID-token claims `email` and
`xms_edov` added under *Token configuration*.

## Alternatives turned down

- **Leave Entra ID unsupported:** turned down; teams on Microsoft 365 are an obvious audience, and
  routing them through another provider (such as a Cognito pool federating Entra ID) is extra setup.
- **Trust Entra ID's email without any claim:** turned down; an Entra tenant's admin can set any email
  on a user, so an unverified domain would reopen the takeover R-4.5.25 closes.
- **Count `xms_edov` only when the issuer is `login.microsoftonline.com`:** turned down as a special
  case that adds no safety (see Decision).
