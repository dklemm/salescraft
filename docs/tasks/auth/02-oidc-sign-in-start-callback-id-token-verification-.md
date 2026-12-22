---
title: 'OIDC sign-in: start, callback, ID token verification, identities and joining'
proposal: docs/proposals/auth.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oidc/, server/internal/auth/, server/internal/workspace/, server/internal/httpapi/, server/internal/app/, server/internal/testutil/, server/migrations/, server/internal/store/, server/internal/telemetry/, server/go.mod, server/go.sum, api/, web/src/api/generated/, server/cmd/crmd/main.go, server/internal/mcp/catalogue.go, server/internal/command/policy.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/01]        # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
alone: yes                   # yes: committed in a batch of its own (migrations, shared configuration, the gate)
spec: [docs/SPEC.md §4.5, docs/SPEC.md §2] # the docs/SPEC.md section(s)
acceptance: [server/internal/oidc/decide_test.go, server/internal/oidc/flow_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Build step 2 of docs/proposals/auth.md (§3.1 `user_identities`, `sessions`; §3.2 `session.create`,
`membership.join`; §3.3 items 1–3, 5–8).

- **Migration.** `user_identities` (global, like `users`): `user_id`, `issuer`, `subject`,
  `created_at`; unique (`issuer`, `subject`) and (`user_id`, `issuer`). `sessions.method`
  (`password` | `oidc`, default `password`) and `sessions.absolute_expires_at` (NULL for password
  sessions).
- **Start.** `POST /v1/auth/oidc/start` (`purpose`: `signin` | `link`; `link` needs the session and its
  CSRF token) answers `{url}` and sets `__Host-crm_oidc` (`crm_oidc` over http, as R-4.5.3): 10
  minutes, HttpOnly, SameSite=Lax, sealed under HKDF info `salescraft/oidc-state/v1`, holding state,
  nonce, PKCE S256 verifier, purpose. `404 oidc_not_configured` without a provider.
- **Callback.** `GET /v1/auth/oidc/callback`: state matches the cookie (then the cookie is cleared),
  code exchanged with the verifier (`client_secret_basic` with a secret, none without), ID token
  verified with go-oidc (signature by JWKS, `iss`, `aud`, `azp`, `exp`, `iat`, nonce); keys cached,
  an unknown key id refetches at most once a minute.
- **The decision** as a pure function in `internal/oidc` (claims, settings, identity, user, membership,
  invite → sign in | link and sign in | join | refuse with reason), per §3.3 item 3: `signin` only in
  `oidc` mode (`password_mode`); `email_verified` must be true and the domain allowed when the list
  is not empty (`oidc_not_allowed`); a known identity signs in its user; else a user with that
  verified email gets the identity linked; a non-member joins. (Blocking is task 04: leave the input
  in the function, always false here.)
- **`membership.join`** (actor `system`, run by the callback): creates the user if missing (email,
  name from `name` or `given_name` + `family_name`), and the membership: from an open invite for the
  email (marked accepted), else member with the newcomer access. One transaction, one event.
- **`link` purpose:** attaches the identity to the signed-in user, either mode; `409 identity_taken`.
- **`session.create`** method `oidc`: event records method and issuer, never tokens or claims other
  than the subject; `absolute_expires_at` = now + 24 h; `Authenticate` refuses past it (`401`).
- **Redirects** to the app, or `/login?error=<code>` (`oidc_not_allowed`, `oidc_failed`,
  `oidc_unavailable`, `password_mode`).
- **Limits and observability:** start and callback on the sign-in limiter per client address
  (R-4.5.7); refusals logged at info; an unreachable provider once at error; spans for discovery,
  exchange, verification; `crm_oidc_signin_total{result}`.
- **Keycloak** for tests: a container started by `server/internal/testutil` (shared per package run, as
  Postgres), with an imported realm: users with and without a verified email in two domains, a
  confidential and a public client, and a second realm as another issuer. Pin the image by digest.
- **Newcomers with no lines.** R-2.3 and `workspace.Join` require a chosen set of one or more lines, but
  the accepted decision (Q1) gives newcomers "no lines" by default. Allow an empty chosen set for the
  member role (the membership, invites, `membership.change_access`, the newcomer access), update R-2.3
  citing docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md, and
  test that such a member sees shared people and organisations and no deal, lead or relationship.
  Found by auth/01's builder.
- **Discovery spans** (proposal §3.3 item 7) were left by auth/01 for this task.
- Run `make gen`.

Rests on docs/proposals/auth.md (accepted 2026-12-22 with its recommendations) and
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md.
Update docs/SPEC.md for what this task builds (the sections in `spec:`), marking every choice the spec
and the proposal leave open as an assumption (`discipline assumptions add`). docs/ is not in `owns`
(as for managed-postgres/01: `main`'s work file owns it); this branch lives in the fork, so change it
anyway and say so under "Built".

Done: the tests below pass, and the gate.

## Tests

- `server/internal/oidc/decide_test.go`: the decision function, table and property tests (rapid): an
  unverified email never links or joins; a refused person never gets a session; a disallowed domain
  is refused whatever else holds.
- `server/internal/oidc/flow_test.go`, against Keycloak and Postgres: newcomer joins (member, newcomer
  access), joins with an invite (its role and access, invite accepted), existing member matched by
  verified email then by subject, unverified email refused, disallowed domain refused, wrong state,
  replayed code, wrong nonce, another realm's token, key rotation, the 24-hour end, `link` and
  `identity_taken`, a session of workspace A invalid on B.
- Fuzz tests (`testing.F`) for the callback's query and the state cookie.
- Tests assert the one log line each failure path expects (error only for the unreachable provider).

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
