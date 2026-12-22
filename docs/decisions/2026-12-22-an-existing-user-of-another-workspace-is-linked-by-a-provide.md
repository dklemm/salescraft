---
title: 'An existing user of another workspace is linked by a provider only through the invite''s one-time link'
date: 2026-12-22
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Daniel Klemm]       # who decided (names or roles); empty when an agent decided alone
area: [auth, tenancy]        # one or two of the spec's areas, e.g. invoicing
spec: ["4.5"]                   # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: 'auth#a20'             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Assumptions docs/assumptions/auth.md#a19 and #a20, raised by the review of auth/02 (security): users are
global and each workspace's admins choose its provider, so one workspace's provider could vouch for a
verified email that belongs to a user of another workspace, link its own identity to that user and
sign in as them. The review built the stricter rule (a member, or an open invite here), which still
let the inviting admins enrol the person without the person doing anything. Daniel Klemm chose a20's
option "confirm by a one-time link sent to their email" and answered a19 the same way. He does not
plan to host other teams, but wants the protection kept: "if its a simple email check then do it".

## Decision

1. A provider links its identity to an existing user who is not a member of the workspace only
   through the invite's one-time link. In oidc mode, an invite to an email that already has an
   account carries its token again (`/accept-invite#token=…`, the token in the fragment, single use,
   7 days, as R-4.5.10). The accept-invite page offers "Accept with <provider>", which starts the flow
   with purpose `accept_invite` and the token; only that flow links the identity to the invited user
   and makes the membership with the invite's role and access.
2. A plain sign-in by such an email (no token) is refused: the person is told to use the link in their
   invite email.
3. Unchanged: a newcomer whose email has no account joins as before; a member, or a user whose
   identity at this provider is already linked, signs in as before.

## Alternatives turned down

- **A member or an open invite here is enough** (what the review built): the inviting admins could
  enrol a user of another workspace without that user ever opening the invite.
- **Any user with the verified email joins and is linked:** one workspace's provider could take over
  another workspace's users.
- **Never match an existing user of another workspace by email:** safe, but such a person could never
  join with their own email.
