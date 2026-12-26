---
title: Password commands re-check the sign-in mode under a share lock on the workspace row
date: 2026-12-22
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth]                 # one or two of the spec's areas, e.g. invoicing
spec: ["4.5"]                # the docs/SPEC.md section(s)
tests: [server/internal/auth/mode_test.go, server/internal/oidc/mode_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: auth/03                # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task auth/03 refuses passwords in `oidc` mode and has the switch to `oidc` end the workspace's
password sessions. A sign-in reads the mode, hashes the password (tens of milliseconds), then creates
the session in another transaction. A switch that commits in between would leave a fresh password
session in a workspace in `oidc` mode, valid for 30 days.

## Decision

Each command that signs in or sets a password with one (`session.create` with method `password`,
`invite.accept`, `password.set`, `password_reset.request`) reads the mode first in its own
transaction with `SELECT sign_in_mode ... FOR SHARE` (`ShareWorkspaceSignInMode`). The switch takes
`LockWorkspace` (`FOR NO KEY UPDATE`), which conflicts with it. Either the switch waits for the command
to commit and then deletes the session it made, or the command waits for the switch and is refused.
The service also checks before hashing (a plain read), so a refusal costs no hash. The lock comes
first in each handler, before any other lock, so it can't deadlock with the switch. Share locks don't
conflict with each other, so concurrent sign-ins don't wait for one another.

## Alternatives turned down

- **The early check alone:** it leaves the race above open.
- **Refusing password sessions in `Authenticate` when the workspace is in `oidc` mode:** it would also
  end the switching owner's session, which R-4.5.31 keeps. It would need a session flag the schema
  doesn't have: `sessions_absolute_end` ties `absolute_expires_at` to method `oidc`.
- **`FOR KEY SHARE`:** it doesn't conflict with `FOR NO KEY UPDATE`, so it serialises nothing.
- **Serializable transactions for these commands:** this needs retries on serialization failures
  everywhere, for one row's read.
