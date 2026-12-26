---
title: 'A member is never blocked: every join lifts the block, and membership.remove reads the mode share-locked'
date: 2026-12-22
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth, tenancy]        # one or two of the spec's areas, e.g. invoicing
spec: ["2", "4.5"]           # the docs/SPEC.md section(s)
tests: [server/internal/workspace/block_test.go, server/internal/oidc/block_test.go, server/internal/auth/invite_oidc_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: auth/04                # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task auth/04 adds `blocked_members`: `membership.remove` blocks in `oidc` mode, `membership.unblock`
and `invite.create` lift a block. A block written while a membership exists (an old invite accepted
with a password after a switch back, say) would refuse a member's provider sign-in later, and a
removal racing a switch to `oidc` could leave a removed member unblocked.

## Decision

- The invariant is "a member is never blocked". `workspace.Join`, which every way of becoming a
  member goes through (`invite.accept`, `membership.join`), deletes the user's block in that
  workspace in the same transaction. `invite.create` lifts the invitee's block in either mode.
- The sign-in decision checks the block of the user it would let in (the identity's user, else the
  email's), for purpose `signin` only; a link is made by a member, who is never blocked.
- `membership.remove` reads the sign-in mode with `ShareWorkspaceSignInMode` (FOR SHARE) first, before
  the membership lock, as the password commands do
  (docs/decisions/2026-12-22-password-commands-re-check-the-sign-in-mode-under-a-share-lo.md): a switch
  to `oidc` (which locks the workspace row) waits for it or is waited for, and the lock order cannot
  deadlock (the switch takes no membership lock).
- Blocking again (not reachable while the invariant holds) upserts: the latest removal wins.

## Alternatives turned down

- **Only `invite.create` and `membership.unblock` lift a block:** leaves blocked members possible
  (invites created before a removal and accepted with a password in `password` mode), whose sign-in
  would then be refused once the workspace switches to `oidc`.
- **`membership.join` re-checks the block in its transaction:** a non-member cannot become blocked
  (blocking needs a membership to remove), so the decision's read is enough.
- **Reading the mode without a lock:** a removal in `password` mode committing after a switch to
  `oidc` would leave the person able to rejoin.
- **Blocking in every mode, applied only in `oidc` mode:** a password-mode removal would then block
  people who never use a provider, and the list of blocked people would fill with them.
