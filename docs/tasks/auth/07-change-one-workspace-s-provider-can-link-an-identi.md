---
title: An existing user of another workspace is linked only through the invite's one-time link
proposal: docs/proposals/auth.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oidc/, server/internal/auth/, server/internal/workspace/, server/internal/i18n/, server/internal/httpapi/, server/internal/app/, server/internal/store/, server/internal/testutil/, server/migrations/, server/internal/command/policy.go, server/internal/mcp/catalogue.go, api/, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/04]               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §4.5, docs/SPEC.md R-4.5.27, docs/SPEC.md R-4.5.10]                     # the docs/SPEC.md section(s)
acceptance: [server/internal/oidc/invite_link_test.go, server/internal/oidc/decide_test.go]               # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
from: 'docs/assumptions/auth.md#a20' # the answered assumption it builds (docs/assumptions/…#aN): the answer approves it
---

## Brief

Build docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md (Daniel
Klemm's answer to docs/assumptions/auth.md#a19 and #a20), as docs/SPEC.md R-4.5.27 now states it.

Today (auth/02, auth/04) a user who has an account but is no member of this workspace is linked and
joins by verified email when an open invite here is for that email. The inviting admins are the ones
who set up the provider, and the invitee never has to open the invite, so this proves nothing about
the mailbox. Change it so the invite's one-time link is the proof:

- **Invite emails in oidc mode:** an invite to an email that already has an account (a user row
  exists) carries its token again: the `/accept-invite#token=…` link of R-4.5.10 (single use, stored
  hashed, 7 days). An invite to an email with no account stays as auth/04 built it (no token: the
  person just signs in). Email texts in all 12 locales (`server/internal/i18n`), written for each
  market.
- **Purpose `accept_invite`:** `POST /v1/auth/oidc/start` takes `purpose: accept_invite` with
  `inviteToken` (in the body, never a URL), only in oidc mode; the sealed state cookie carries the
  token. The callback runs `invite.accept` in its OIDC form: the token must be valid (else the
  R-4.5.11 codes, redirected as `/login?error=<code>`), the provider's verified email need not match
  the invite's email (the token is the proof), the identity is linked to the invited user
  (`identity_taken` if it belongs to another user) and the membership gets the invite's role and
  access; the invite is marked accepted, a block is lifted (R-4.5.35), then `session.create`.
- **The sign-in decision:** an email match with an existing user who is no member and has no identity
  at this issuer is refused without the token: `oidc_invite_link_needed`, redirected as
  `/login?error=oidc_invite_link_needed` (the web message, in auth/05: "Open the link in your invite
  email to join <workspace>"). Newcomers whose email has no account, members, and users whose identity
  at this issuer is linked are unchanged.
- Update R-4.5.27 / R-4.5.28 (the redirect codes) and the contract text; run `make gen`.
- docs/ is not in `owns` (main's work file owns it), as for the other auth tasks: change the spec
  anyway and say so under "Built".

Done: the tests below pass, and the gate.

## Tests

- `server/internal/oidc/decide_test.go`: the decision, table and property tests (rapid): an existing
  non-member user is never linked or joined by email without a valid invite token; a valid token links
  whatever email the provider sends; newcomers and members are unchanged.
- `server/internal/oidc/invite_link_test.go`, against Keycloak and Postgres: a user of workspace A is
  invited to B (oidc mode); a plain sign-in at B is refused `oidc_invite_link_needed` and creates
  nothing; accepting with the link links and joins with the invite's role and access; the token works
  once; an expired, revoked or unknown token is refused with its code; another user's identity is
  `identity_taken`; the invite email carries the link only for an email with an account.
- i18n catalogue tests cover the changed invite email in every locale.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
