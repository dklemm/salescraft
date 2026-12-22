---
title: An invite accepted with the provider is one invite.accept transaction that also makes the session
date: 2026-12-22
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth]                 # one or two of the spec's areas, e.g. invoicing
spec: ["4.5"]                # the docs/SPEC.md section(s)
tests: [server/internal/oidc/invite_link_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: auth/07                # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task auth/07 adds purpose `accept_invite` to the sign-in with a workspace's provider (R-4.5.27). The
brief describes the callback as `invite.accept` in its OIDC form "then `session.create`".

## Decision

`invite.accept` has two forms on one command (input `method`: empty for the password form, `oidc` for
the provider's). The provider's form, run as the invitee in one transaction, checks the workspace is
in `oidc` mode (share-locked first, as R-4.5.32's commands do), locks and checks the invite, makes the
user when the invite's email has none, links the identity (`insertIdentity`: `identity_taken`,
`identity_already_linked`), makes the membership with the invite's role and access (which lifts a
block), marks the invite accepted and makes the provider's session (method `oidc`, the 24-hour end of
R-4.5.29). Its event records the invite, the user, whether they are new, the method, the issuer and the
subject. This is how the password form already works: it too makes its session itself. The sign-in
flow (`oidc.Flow`) calls `auth.Service.AcceptInviteWithProvider` and sends its refusals to the sign-in
page with their own codes.

## Alternatives turned down

- **`invite.accept`, then `session.create` (with `linked`) as a second command:** a failure between
  the two (the identity taken meanwhile) would leave a member whose identity is not linked; their next
  plain sign-in would then be refused (`oidc_invite_link_needed` by their email, or a newcomer made for
  another email). One transaction leaves nothing half done, and the output stays the session as in the
  password form.
- **A command of its own (`invite.accept_with_provider`):** a second name for the same act; the event
  log and the policy tables would have to know both.
- **Keeping `membership.join`'s by-email path (an open invite for the email) next to the link:** the
  decision of a20 turns that path down; `membership.join` now joins an existing user only by an
  identity linked to them, and its `byEmail` input and `oidc_join_not_invited` refusal are gone.
