---
title: 'Sign-in design: global sessions and workspace directory, signed double-submit CSRF, in-memory rate limits, net/smtp'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth, tenancy]        # one or two of the spec's areas, e.g. invoicing
spec: ['4.4', '4.5', '5.3']  # the docs/SPEC.md section(s)
tests: [server/internal/auth/session_test.go, server/internal/auth/invite_test.go, server/internal/auth/reset_test.go, server/internal/auth/password_test.go, server/internal/store/isolation_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/05          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/05 (auth: passwords, sessions, CSRF, rate limits, invites, password reset) left the
technical shape open: where sessions and the host-to-workspace lookup live under row-level security,
how CSRF is checked, where rate limits are counted, how mail is sent, and how sign-in fits the command
layer ("every change is a command").

## Decision

- **Workspace directory:** a global table `workspace_slugs (slug, workspace_id)`, read-only to
  `crm_app`, kept in step with `workspaces` by a `SECURITY DEFINER` trigger (insert, slug change).
  A request's host is resolved to a workspace before any tenant transaction exists; `workspaces` keeps
  `FORCE ROW LEVEL SECURITY`.
- **Sessions are a global table**, keyed by the SHA-256 of a 256-bit random token, carrying
  `workspace_id`: the lookup happens before the workspace is known to be the session's, and the query
  filters by the request's workspace, so a session of A is never valid on B (R-4.5.5). Password
  changes revoke the user's sessions in every workspace in one statement.
- **CSRF: signed double-submit token** (OWASP's recommended variant): `HMAC-SHA256(CRM_SESSION_KEY,
  "crm csrf v1" || session token hash)`, handed out in the `Me` body and a readable cookie, checked in
  constant time from `X-CSRF-Token` on every non-safe method of a cookie-authenticated request. No
  server-side state; tied to the session, so a cookie planted by a sibling subdomain does not pass.
- **Cookies** take the `__Host-` prefix whenever they are `Secure` (no `Domain`, `Path=/`), so another
  workspace's subdomain cannot set or shadow them.
- **Rate limits in memory**, fixed windows per key (client address, email), in the crmd process.
- **Sign-in runs through the command layer** of the auth service (its own registry of
  `session.create`, `session.revoke`, `invite.accept`, `password_reset.request`, `password.set`, with
  permission `account`, never granted to agents), so each writes exactly one event in its
  transaction; the public registry holds only `invite.create` and `invite.revoke`. Secrets are kept
  out of events by the inputs' `EventArguments` and unexported output fields.
- **Sliding expiry is written outside the command layer** (`TouchSession`, at most every 5 minutes):
  it is bookkeeping, not a change anyone made, and an event per request would flood the log.
- **Reset emails are sent in the background** (tracked, waited for at shutdown), so the 202 answer
  takes the same time for every email (R-4.5.15).
- **SMTP with the standard library** (`net/smtp`: STARTTLS when offered, implicit TLS for `smtps://`,
  PLAIN auth), messages composed by hand (quoted-printable body, RFC 2047 subject, CR/LF refused in
  headers).
- **argon2id from `golang.org/x/crypto/argon2`** (BSD-3-Clause; already in the module graph, now a
  direct dependency).
- **Mailpit** (`axllent/mailpit`, MIT, pinned by digest) is the real SMTP server in tests (E5).

## Alternatives turned down

- Sessions as a tenant table: the lookup would need the workspace set first and a second lookup to
  revoke across workspaces; nothing is gained since the query filters by workspace anyway.
- Resolving the host with `NO FORCE` on `workspaces` or a `BYPASSRLS` role: weakens the tenancy rules
  (§4.4); a `SECURITY DEFINER` lookup function was turned down for a plain table the isolation test
  can declare global with its reason.
- Synchronizer CSRF tokens stored per session (state and a write per session for no extra safety);
  plain (unsigned) double-submit cookies (vulnerable to cookie tossing from a sibling subdomain);
  relying on `SameSite=Lax` alone (the task requires the header; Lax does not cover every browser and
  method).
- Rate limits in Postgres or Redis: a write per attempt, or a new service, for a single-instance
  deployment (§4.6). To revisit when crmd runs as several instances.
- A mail library (go-mail, gomail): a dependency for what `net/smtp` does in under 150 lines.
- bcrypt or scrypt: argon2id is the OWASP first choice; bcrypt also truncates at 72 bytes.
- Recording each session touch as an event: floods the log with non-changes.

## Conventions taken during the build

- Tokens are base64url without padding (43 characters) and travel in the URL fragment (`#token=`), so
  they never reach access logs or `Referer`.
- Login verifies against a fixed dummy hash for unknown emails, so timing does not reveal accounts.
- The client address is the last `X-Forwarded-For` entry (the one Caddy appends).
