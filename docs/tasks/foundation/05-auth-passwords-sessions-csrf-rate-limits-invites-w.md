---
title: 'Auth: passwords, sessions, CSRF, rate limits, invites with line access, password reset by SMTP'
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/, api/, Makefile] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/04]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [2, 4.5]               # the docs/SPEC.md section(s)
acceptance: [server/internal/auth/password_test.go, server/internal/auth/session_test.go, server/internal/auth/invite_test.go, server/internal/auth/reset_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T16:36:49.350Z'
base: 0c033b4f600b0b04fa3fdfdb4661a3561747c255
built: '2026-12-14T17:12:20.831Z'
built-tree: b44337c648f33f747a7127ebf10694ce6be60b43
units: [api-contract, dependencies, server-core, server-tenancy-auth]
blocked-by:
---

## Brief

Step 5 of the foundation proposal: authentication (spec §4.5; foundation answers Q1–Q4).

- Passwords: argon2id with current OWASP parameters (verify against the OWASP Password Storage Cheat
  Sheet and cite it in a comment); length 12 to 128; no composition rules.
- Sessions: random 256-bit token stored hashed (SHA-256) in `sessions` (global: id hash, user_id,
  workspace_id, created_at, expires_at 30 days sliding, last_seen); cookie `HttpOnly`, `Secure` (except
  over http in dev/tests), `SameSite=Lax`, scoped to the workspace host.
- Workspace resolution middleware: subdomain of `CRM_BASE_DOMAIN`, or the `CRM_SINGLE_WORKSPACE` slug.
  A session for workspace A is never valid on B.
- CSRF: double-submit token (header `X-CSRF-Token`) for cookie-authenticated non-GET requests.
- Login rate limits per IP and per email *(convention: where they are kept)*; a failed login is not an
  error log.
- Invites: `invite.create` (email, role, all lines or a set of lines), `invite.revoke`, `invite.accept`
  (token → creates the user if new, sets the password, creates the membership with exactly the invite's
  role and access). Tokens single-use, stored hashed, expire in 7 days. Email over SMTP (`CRM_SMTP_URL`),
  rendered from templates in `server/internal/i18n` in the invitee's locale, all 12 locales written per
  CLAUDE.md's translation rule.
- Password reset: request (always 202, no user enumeration), emailed link (1 h, single use), set a new
  password, all other sessions revoked.
- Implement the set-password link for `crmd admin create-workspace` from task 04.
- Email without SMTP and link origins (decision
  docs/decisions/2026-12-14-configuration-database-required-one-of-base-domain-or-single.md, spec §4.6):
  when `CRM_SMTP_URL` is unset, the mailer writes each email (recipient, subject, body with links) to
  stdout as plain text, never through the structured logger or OTLP; links use the workspace subdomain of
  `CRM_BASE_DOMAIN` in hosted mode and `CRM_PUBLIC_URL` in single-workspace mode. Test both paths.
- REST endpoints for login, logout, me, invite accept, reset request/confirm via huma; any that change
  data write an event in the workspace.
- Add rule IDs to docs/SPEC.md for what this task builds, each named by a test.

Read first: CLAUDE.md (rules), docs/SPEC.md §4 (architecture), docs/proposals/foundation.md (§3 design,
§5 tests), .agents/review-context.md ("architecture", "tests"). Tool versions from mise.toml. Docker is the
host's rootless daemon (see .agents/ENVIRONMENT.md): if test containers' ports are unreachable from the
sandbox, record it in ENVIRONMENT.md "Gotchas" and add a `make test-server-docker` runner as described
in /discipline:stack's go-react-postgres example. Check every new dependency (maintained, licence not
AGPL/SSPL/BUSL) and pin it. Keep `make check` green; never weaken lint.

## Tests

- `password_test.go`: hash/verify round trip (rapid), wrong password fails, parameters as specified.
- `session_test.go`: cookie flags; expiry and sliding; cross-workspace use rejected; fuzz test of cookie
  parsing (`testing.F`).
- `invite_test.go`: with Mailpit (testcontainers): the invite email arrives with a working link;
  accepting creates a membership with exactly the invite's role and lines; reuse, expiry and revoked
  invites rejected.
- `reset_test.go`: no enumeration (same response for unknown emails); link works once; other sessions
  revoked.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Package `server/internal/auth` (passwords, tokens and cookies, origins, mailer, rate limits, the
  service with its sign-in commands, invites, reset); `server/internal/i18n` (email templates, 12
  locales); `server/internal/httpapi/auth.go` (workspace middleware, session authenticator with CSRF,
  `/v1/auth/*`); migration `00004_auth.sql` (workspace_slugs, sessions, invites, invite_lines,
  password_tokens); `workspace.Join`; permission `account`; `CRM_PUBLIC_URL` read (optional until
  foundation/09); `crmd admin create-workspace` prints a real set-password link.
- Spec: §2 (account row, invites), R-3.1.1, §4.4 tables, §4.5 rules R-4.5.1 to R-4.5.17, §4.6, §5.3
  codes and 429.
- Decision: docs/decisions/2026-12-14-sign-in-design-global-sessions-and-workspace-directory-signe.md.
- Assumptions (docs/assumptions/foundation.md, numbered as listed by the workflow): rate-limit numbers
  in memory (a26), client address from X-Forwarded-For (a27), Secure/`__Host-` cookies (a28), token in
  the link's fragment and the link paths (a29), existing users accept with their password (a30), invite
  locale (a31), sender address (a32), set-password link 7 days (a33), invite and link error codes
  (a34), permission `account` (a35), sign-in on accept/reset (a36), a failed SMTP send fails
  invite.create (a37), reset requests over the limit dropped silently (a38), link origin fallback in
  single mode (a39), password change revokes sessions in every workspace (a40).
