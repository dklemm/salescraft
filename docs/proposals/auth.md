---
title: Sign in with an OpenID Connect provider instead of passwords
status: built                # proposal | accepted | building | built | dropped
date: 2026-12-22
accepted-by: [Daniel Klemm]
accepted: 2026-12-22
area: [auth, tenancy]
decisions: [docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md] # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

On 2026-12-22, Daniel Klemm asked for sign-in through "cognito or general auth" and chose the general
form: "yes, any OIDC provider". After the first draft, he set the scope: "I want to replace the
internal auth, so who can sign-in is determined by the provider. well not replace but one or the
other." So each workspace signs in either with its passwords, as today, or with its OIDC provider,
never with both. In provider mode, the provider decides who gets in.

Cognito is one provider among others (Google, Microsoft Entra ID, Okta, Keycloak, Authentik), not a
special case. SalesCraft is open source and self-hosted, so most instances will use another provider.
The spec already plans this: "OIDC/SSO later" (§4.5, §7 "Later"). The product owner, Wille Faler, has
not seen this proposal yet. The open questions in §Q are his when it is offered upstream.

## Summary

- **One sign-in mode per workspace:** `password` (today's sign-in, and the default) or `oidc`.
  Switching is an owner's command.
- **In `oidc` mode, the provider decides who gets in:**
  - Anyone the provider authenticates, with a verified email, can sign in.
  - Someone the CRM doesn't know yet joins on their first sign-in, with the role and line access the
    workspace sets for newcomers (Q1).
  - An open invite for their email sets a different role or access in advance.
- **Passwords are off in `oidc` mode:**
  - Password sign-in, setting a password, password reset and accepting an invite with a password all
    answer `403 password_signin_disabled`.
  - Passwords aren't deleted. Users are global and may sign in to another workspace with their
    password.
- **Switching modes:**
  - To `oidc`: the owner must first sign in with the provider once, so a mistyped setting can't lock
    them out. Existing members are matched by their verified email on their first sign-in.
  - Back to `password`: an owner can switch back, and the operator can too, from the command line, if
    the provider breaks. Members without a password then use "forgot password".
- **Removing someone:** removing a member in the CRM blocks them in that workspace. They don't rejoin
  on their next sign-in while the provider still lets them in (Q3).
- **The flow:**
  - authorization code with PKCE, state and nonce;
  - the ID token is checked with `coreos/go-oidc`, not with checks we write ourselves;
  - the client secret is stored encrypted.
- **Unchanged:** agents' credentials and OAuth (§3.13), capture tokens and ingest keys. They don't sign
  in as people.
- **Size:** six build steps, about 7 days. It's tested against Keycloak in a container and checked by
  hand against a Cognito user pool and Google.

## Assumptions

Each of these is built as recommended unless §Q says otherwise:

- **Newcomers** (Q1): they join as members with a default line access chosen in settings, which starts
  as "no lines". They then see only shared people and organisations until an admin gives them lines.
- **Email domains** (Q2): an optional list of allowed email domains. It is needed for a provider that
  admits anyone, such as plain Google accounts.
- **Removal** (Q3): a removed member is blocked in the workspace until an admin lets them back in.
- **Roles** (Q4): set in the CRM, not read from the provider's groups.
- **Session length** (Q5): a provider sign-in lasts 24 hours. Signing in again is one click while the
  provider's own session is alive.
- **Providers** (Q6): one per workspace.
- **Who sets the provider up** (Q7): each workspace does, by its owners and admins. Only owners switch
  the mode.
- **Signing out** (Q8): it ends only the CRM session.
- **Private networks** (Q9): a provider on a private network is refused unless the operator allows it.

## Purpose fit

Section 0 describes users as small teams that "run it themselves or on an instance someone runs for
several teams". Those teams already have Google Workspace, Microsoft 365 or their own identity
provider, and Pipedrive, which we want to replace, lets them sign in with it. Letting the provider
decide who gets in means:

- people are added and removed in one place, not twice;
- nobody has a SalesCraft password to forget or reuse;
- multi-factor authentication is the provider's job.

This serves "the team uses it daily instead of Pipedrive or spreadsheets".

It comes close to the "Large enterprises" non-goal. Mapping groups to roles, SCIM provisioning and
several providers per workspace are enterprise needs, so they stay out (Q4, Q6).

## 1. Current state

- **Sign-in is email and password only.**
  - `server/internal/auth/session.go:143` (`Login`) checks the password and creates a session through
    `session.create` (`session.go:82`).
  - A session is a global row in `sessions` (`server/migrations/00004_auth.sql`), tied to one
    workspace. It lasts 30 days and slides with use (R-4.5.3 to R-4.5.5).
- **Users are global and identified by email** (`server/migrations/00003_members.sql:19`).
  `password_hash` is NULL until a password is set.
- **Invites** carry a role and line access. Accepting one sets a password or checks the existing one
  (R-4.5.10 to R-4.5.13, `server/internal/auth/invite.go`).
- **New workspaces:** `crmd admin create-workspace` prints the owner's set-password link (R-3.1.1).
- **Routes and pages:** the routes are `/v1/auth/...`, mounted in
  `server/internal/httpapi/auth.go:286`. The pages are in `web/src/features/auth/`.
- **Safe fetching exists already.** `server/internal/oauth/cimd.go` fetches only from public addresses,
  checked when the connection is made, with no redirects and with size and time limits
  (docs/decisions/2026-12-16-client-id-metadata-documents-are-fetched-with-the-address-ch.md). A
  provider's discovery document and keys need the same protection.
- **Missing:**
  - an OIDC client;
  - a place for a provider's settings and the workspace's sign-in mode;
  - a link from a user to an identity at a provider;
  - a way to block a removed member.

## 2. Requirements and sources

- **The standards.**
  - OpenID Connect Core 1.0, §3.1: the authorization code flow.
  - Core §3.1.3.7: ID token validation (`iss`, `aud`, `azp`, `exp`, `iat`, `nonce`, the signature).
  - OpenID Connect Discovery 1.0: `<issuer>/.well-known/openid-configuration`, whose `issuer` must
    equal the configured one exactly.
  - Sources: https://openid.net/specs/openid-connect-core-1_0.html and
    https://openid.net/specs/openid-connect-discovery-1_0.html
- **PKCE** (RFC 7636, S256) on every flow, including flows with a client secret (RFC 9700 §2.1.1)
  **(verify)**.
- **An identity is the pair (issuer, `sub`).** `sub` is unique and stable only within one issuer
  (Core §2), and the email is never the identity.
- **Email is trusted only when `email_verified` is `true`** (Core §5.1).
  - This matters more here than in a design with invites only: the email decides whether someone
    joins and which existing member they are.
  - In the "nOAuth" class of attack, a provider lets a user set any email, and a client that trusts it
    hands over someone else's account.
  - Google sends `email_verified` **(verify)**.
  - Cognito sends it for users in the pool. For federated users it depends on the attribute mapping
    **(verify)**.
  - Microsoft Entra ID doesn't send it by default. Its optional claim `xms_edov` says whether the
    email's domain is verified **(verify)**:
    https://learn.microsoft.com/entra/identity-platform/migrate-off-email-claim-authorization
  - Without a verified email, a person can't sign in. The settings page's check step says so when the
    test sign-in has none.
- **Some providers admit anyone.** An issuer such as `https://accounts.google.com` authenticates every
  Google account in the world. With it, "the provider decides" means "anyone decides", which is why
  allowed email domains exist (Q2).
  - The settings page warns when the list is empty.
  - There's no special case per provider (E4).
- **Client authentication:** `client_secret_basic` with a secret, or a public client with PKCE without
  one. Cognito app clients can be made without a secret. Google and Entra web apps have one
  **(verify)**.
- **Redirect URI:** `<workspace origin>/v1/auth/oidc/callback`. In self-hosting mode the origin is
  `CRM_PUBLIC_URL`. The settings page shows the URI, ready to copy.

## 3. Design

### 3.1 Data

- **`workspaces.sign_in_mode`:** `password` or `oidc`, default `password`. Migrating changes no
  existing workspace.
- **`oidc_providers`:** a tenant table, at most one row per workspace (`workspace_id` is its primary
  key). It has the standard RLS policy and a cross-tenant isolation test. Its columns:
  - `display_name` (1 to 60 characters), `issuer` (an `https` URL) and `client_id`;
  - `client_secret_sealed` (nullable);
  - `allowed_domains` (text[], lower case, may be empty);
  - the newcomers' line access, `newcomer_all_lines` and `newcomer_lines` (empty means none);
  - `version` and `created_at`.
- **The sealed client secret** *(convention)*:
  - It's encrypted with AES-256-GCM under a key derived from `CRM_SESSION_KEY` by HKDF-SHA256 (info
    `salescraft/oidc-client-secret/v1`). The workspace ID is the additional data, so a sealed secret
    can't be moved to another workspace.
  - Queries answer only `hasClientSecret`, and events never hold the secret.
  - Changing `CRM_SESSION_KEY` already signs everyone out; it now also makes the secrets unreadable.
    Provider sign-in then answers `503 oidc_unavailable` until an admin enters the secret again. If
    the workspace is in `oidc` mode, that means the operator switches it to `password` meanwhile.
  - A secret the provider issued can't be derived the way ingest keys are (R-3.10.2), so it is stored.
- **`user_identities`:** a global table, like `users`. Its columns are `user_id`, `issuer`, `subject`
  and `created_at`. (`issuer`, `subject`) is unique, and so is (`user_id`, `issuer`).
- **`blocked_members`:** a tenant table of `user_id`, `blocked_by`, `blocked_at` and an optional
  `reason` (Q3).
- **`sessions`:** gains `method` (`password` or `oidc`) and a nullable `absolute_expires_at` (Q5).

### 3.2 Commands, all through the command layer

- **`oidc_provider.set`** (`displayName`, `issuer`, `clientId`, optional `clientSecret`,
  `allowedDomains`, newcomer access; If-Match).
  - Permission `members`: owners and admins (Q7).
  - Before saving, it fetches the discovery document and refuses one whose `issuer` differs
    (`422 oidc_issuer_mismatch`), or that is unreachable or not public (`422 oidc_issuer_unreachable`).
  - Leaving `clientSecret` out keeps the stored secret, and an empty string clears it.
  - In `oidc` mode, a change to `issuer` or `clientId` is refused (`409 sign_in_mode_oidc`). Switch to
    `password` first, so a typo can't lock everyone out.
- **`oidc_provider.remove`:** refused in `oidc` mode, for the same reason.
- **`workspace.set_sign_in_mode`** (`mode`; If-Match):
  - Owners only.
  - To `oidc`, the owner running it must already have an identity at this workspace's provider
    (`409 owner_not_linked`). They get one with the check step's test sign-in (§3.3, purpose `link`).
  - Switching to `oidc` ends every password session in the workspace except the owner's.
  - Its event records the mode.
- **`crmd admin sign-in-mode --workspace <slug> password`:** the way out when the provider breaks. Its
  event has the actor `system` *(convention)*.
- **`session.create`:** gains method `oidc`. The event records the method and the issuer, never a
  token or a claim other than the subject.
- **`membership.join`:** new. The callback runs it for a newcomer as actor `system`, for the user the
  claims name. It creates the user if there is none, with their verified email and their name from
  `name`, or from `given_name` and `family_name`. It also creates the membership. Its role and access:
  - from an open invite for that email, if there is one, which it marks accepted;
  - otherwise member, with the newcomer access.
- **`membership.remove`:** in `oidc` mode it also adds the user to `blocked_members`, besides deleting
  the membership and its sessions (R-2.4, R-4.5.5).
- **`membership.unblock`** (permission `members`): lets a blocked person back in. They rejoin on their
  next sign-in, as a newcomer.
- **Invites** still work in `oidc` mode as advance settings of role and access.
  - `invite.create` sends an email that says "sign in with <name> at <workspace URL>", with no token
    to accept.
  - An invite also unblocks the person *(convention)*: inviting someone is the clearest sign of
    wanting them back.
- **Names and emails stay put after the first sign-in** *(convention)*. A later email change at the
  provider doesn't rename the user: users are global, their email is unique, and the identity is the
  subject, not the email.

### 3.3 The flow

1. **Start.** `POST /v1/auth/oidc/start` (`purpose`: `signin`, or `link`, which needs a session and its
   CSRF token) answers `{url}`, and the page goes there.
   - It sets `__Host-crm_oidc`, a 10-minute cookie: `HttpOnly`, `SameSite=Lax` and sealed under its
     own HKDF info.
   - The cookie holds the state, nonce, PKCE verifier and purpose. There's no table *(convention)*.
2. **Callback.** The provider sends the browser back to `GET /v1/auth/oidc/callback?code&state`. The
   callback:
   - checks the state against the cookie, then deletes the cookie;
   - exchanges the code, with the verifier;
   - verifies the ID token with go-oidc, against the provider's keys and the nonce.
3. **`signin`** works only in `oidc` mode (`403 password_mode` otherwise).
   1. The email must be verified, and its domain allowed when the list isn't empty (`oidc_not_allowed`).
   2. A blocked person is refused (`oidc_blocked`).
   3. A known identity signs in its user.
   4. Otherwise, a user with that verified email gets the identity linked.
   5. A user who isn't yet a member joins through `membership.join`.
   6. Then `session.create`.
4. **`link`** works in either mode. It attaches the provider's identity to the signed-in user, and is
   how the owner prepares the switch. An identity linked to someone else answers `409 identity_taken`.
5. **The end.** The callback redirects into the app, or to `/login?error=<code>` with a message in the
   person's language:
   - `oidc_not_allowed`: "<email> can't sign in to <workspace>." The only person who sees this email is
     the one who just signed in.
   - `oidc_blocked`: "Your access to <workspace> was removed. Ask an admin."
   - `oidc_failed`: a state mismatch, a refusal by the provider or an invalid token.
   - `oidc_unavailable`.
6. **Fetching and caching.** The discovery document and keys are fetched with the public-address
   fetcher, which moves out of `internal/oauth` into a package of its own *(convention)*.
   - They're cached in memory for an hour.
   - A key ID the cache doesn't know refetches the keys, at most once a minute.
7. **Limits and observability.**
   - Start and callback are limited per client address by the sign-in limiter (R-4.5.7).
   - A refused sign-in is an expected outcome, logged at info.
   - A provider that can't be reached is a failed dependency, logged once at error.
   - Metric: `crm_oidc_signin_total{result}`. Spans cover discovery, the code exchange and the
     verification.
8. **Session length** (Q5). A provider session gets `absolute_expires_at` 24 hours after sign-in. After
   that the app shows the sign-in page. One click signs the person in again while the provider still
   lets them in, and fails when it doesn't.

### 3.4 Web

- **Sign-in page.** It reads `GET /v1/auth/methods`, which is public and answers `{mode,
  oidc: {displayName} | null}`.
  - In `oidc` mode, the page shows only "Sign in with <name>".
  - In `password` mode, it shows today's form.
- **Settings → Sign-in** (owners and admins):
  - the provider form, with the redirect URI to copy;
  - a "Check" step: the discovery, then a test sign-in, which links the admin's identity;
  - allowed domains, with a warning when the list is empty;
  - newcomers' line access;
  - the mode switch, owners only, with the outcome stated before OK (ADR-style: nothing changes until
    OK, §5.1): "Passwords stop working. People sign in with <name>. Everyone the provider lets in,
    with a verified email in <domains>, can join."
- **Members page.** It shows blocked people, with "let back in". In `oidc` mode, the remove dialog
  says the person will be blocked.
- **Invites.** In `oidc` mode, the accept-invite page just sends the person to sign in.
- **Translations.** Every new text appears in the 12 locales, written for each market
  (`.agents/review-context.md`, "localisation").
- **`deploy/README.md`** gets setup notes for Cognito, Google (with allowed domains), Entra ID (with
  `xms_edov`) and Keycloak, naming only what was tested (§5).

## 4. Options considered

- **Passwords and provider side by side** (the first draft): turned down by Daniel ("one or the
  other"). Two ways in means two places to remove someone.
- **Replacing passwords for the whole instance:** turned down ("well not replace"). A workspace without
  a provider still needs passwords, and so do self-hosters starting out.
- **An external auth service (Ory, Zitadel, Authentik) in front of crmd:** turned down already for
  v0.1 (docs/proposals/foundation.md §4), as one more service. Still turned down: OIDC in crmd is a
  library, not a process.
- **Cognito only, with its SDK and hosted UI:** turned down by Daniel ("any OIDC provider").
- **SAML:** turned down for now. Our users' providers all speak OIDC, and SAML is an enterprise need.
- **Our own ID token verification:** turned down, because JOSE checks are easy to get subtly wrong
  (E6).
  - `coreos/go-oidc/v3` with `golang.org/x/oauth2` is small and widely used, and pulls in only
    `go-jose/v4`.
  - `zitadel/oidc` is mostly provider-side code we don't need.
- **State in a database table:** a sealed cookie needs no cleanup job, and the flow takes minutes.
- **Trusting an email without `email_verified`:** turned down. It is the nOAuth hole (§2), and here it
  would also let a stranger join.

## 5. Tests and verification

- **Unit and property tests:**
  - The sign-in decision as a pure function, from the claims, the workspace's settings, the identity,
    the user, the membership, the block and the invite, to sign in, join, link or refuse. It's
    property-tested: a refused or blocked person never gets a session, and an unverified email never
    links or joins.
  - Sealing: round trip, tampering and the wrong workspace.
  - Fuzz tests for the callback's parameters and the cookie.
- **A real provider:** Keycloak, started by the tests (E5), with an imported realm. The realm has users
  with and without a verified email and in two email domains, a client with a secret and a public
  client, and a second realm as a different issuer. The tests cover:
  - joining as a newcomer, and joining with an invite;
  - matching an existing member by email, then by subject;
  - refusing an unverified email, a domain not on the list, a blocked person, a wrong state, a replayed
    code and a wrong nonce;
  - key rotation;
  - switching the mode, including `owner_not_linked`;
  - passwords refused in `oidc` mode;
  - the operator's switch back;
  - the 24-hour limit.
- **Isolation:** cross-tenant tests for `oidc_providers` and `blocked_members`. A session made through
  workspace A's provider isn't valid on B (R-4.5.5). A user blocked in A can still join B.
- **The address check:** an issuer on a private address is refused unless the operator allows it (Q9).
- **Browser journeys** (`make e2e`, with Keycloak in the e2e stack):
  - set up the provider and switch the mode;
  - a newcomer signs in;
  - remove a member, who is then refused, then let them back in.
- **A manual check** before the proposal is marked built: a Cognito user pool, and Google with an
  allowed domain. Each is recorded in "Built" with its date.

## 6. Build steps

| # | Step | Estimate |
|---|---|---|
| 1 | Shared public-address fetcher (out of `internal/oauth`); `oidc_providers` with sealed secret, allowed domains and newcomer access; `oidc_provider.set` / `.remove` with the discovery check; `workspaces.sign_in_mode`; `GET /v1/auth/methods`; spec §2, §4.5 | 1 d |
| 2 | Sign-in flow: start, callback, go-oidc verification, `user_identities`, the sign-in decision, `membership.join` (with invites), `session.create` method `oidc`, 24-hour sessions; Keycloak test container; metrics and spans | 2 d |
| 3 | Mode switching: `workspace.set_sign_in_mode` (owner must be linked; ends password sessions), passwords refused in `oidc` mode, `crmd admin sign-in-mode`; `link` purpose | 1 d |
| 4 | Blocking: `blocked_members`, `membership.remove` blocks in `oidc` mode, `membership.unblock`, invites unblock; invite emails in `oidc` mode | 1 d |
| 5 | Web: sign-in page by mode, Settings → Sign-in (form, check, domains, newcomer access, mode switch), blocked people on the members page; 12 locales | 1½ d |
| 6 | Keycloak in the e2e stack and the browser journeys; `deploy/README.md` provider setup; spec §7 ("SSO/OIDC" leaves "Later"); manual Cognito and Google check | ½ d |

## Q. Questions for the user

1. **What does someone get the first time the provider lets them in?**
   - (a) The member role, with a line access set in settings that starts as "no lines". An admin then
     gives them lines *(recommended)*. Getting in is the provider's call, and seeing deals is the
     CRM's.
   - (b) The same, but they wait as "pending" until an admin approves them. This is safer, but someone
     the provider already approved still waits.
   - (c) The member role with all lines. This is the fastest, but everyone the provider admits sees
     every deal.
2. **Allowed email domains.**
   - (a) An optional list, with a warning when it's empty *(recommended)*.
   - (b) Required. This is safe against "any Google account", but a no-op for Cognito or Entra
     pools that are already closed.
   - (c) None: the provider alone decides.
3. **Removing someone in the CRM while the provider still lets them in.**
   - (a) It blocks them in the workspace until an admin lets them back in *(recommended)*.
   - (b) It only ends their membership and sessions. They rejoin on their next sign-in as a newcomer,
     so they have to be removed at the provider too.
4. **Roles from the provider's groups** (for example `cognito:groups` or `groups`).
   - (a) Not now: roles are set in the CRM *(recommended)*.
   - (b) Map one claim's groups to owner, admin or member on every sign-in. The provider would then
     decide roles too, and the CRM's role commands would be refused in `oidc` mode.
5. **How long does a provider sign-in last?**
   - (a) 24 hours, then one click to sign in again *(recommended)*. Someone removed at the provider
     loses access within a day.
   - (b) Like passwords: 30 days after the last use. A person removed only at the provider keeps
     working until then.
6. **How many providers per workspace?**
   - (a) One *(recommended)*. Cognito, Keycloak and the like can federate several behind one.
   - (b) Several, each with its own button.
7. **Who sets up the provider and switches the mode?**
   - (a) Owners and admins set up the provider, and only owners switch the mode *(recommended)*.
   - (b) Owners only, for both.
   - (c) The operator, in environment variables, for the whole instance.
8. **Signing out.**
   - (a) It ends the CRM session only *(recommended)*.
   - (b) It also signs out of the provider (RP-initiated logout), and with it out of the person's other
     apps.
9. **A provider on a private network** (Keycloak on the office LAN).
   - (a) Refused unless the operator sets `CRM_OIDC_PRIVATE_ISSUERS=on` *(recommended)*. Otherwise a
     workspace admin could make crmd reach internal addresses.
   - (b) Always allowed.

## Q-a. Answers

- 2026-12-22, Daniel Klemm, on the first draft: any OIDC provider, not Cognito only ("yes, any OIDC
  provider"). A workspace signs in with passwords or with its provider, not both, and in provider mode
  the provider decides who gets in ("I want to replace the internal auth, so who can sign-in is
  determined by the provider. well not replace but one or the other."). This replaced the first draft's
  questions on who may sign in (members and invitees only), linking, and an optional "require" switch.
  It also dropped TOTP (password mode is unchanged).
- Accepted by Daniel Klemm, 2026-12-22. Recommendations accepted.

## Built

- **Browser journeys (auth/06), 2026-12-22:** `web/e2e/oidc.spec.ts` in `make e2e`, against Keycloak
  26.8.4 in the e2e stack: set up, check and switch; a newcomer joins with no lines and gets one; a
  domain outside the list refused; removal blocks, letting back in works; back to passwords. It runs
  last and alone (docs/decisions/2026-12-22-the-provider-journeys-run-last-and-alone-against-a-keycloak-.md).
- **The (verify) marks of §2**, checked against the primary sources on 2026-12-22:
  - PKCE with a client secret: RFC 9700 §2.1.1 makes PKCE RECOMMENDED for confidential clients and
    required for public ones, S256 the only method that hides the verifier. Confirmed.
  - Google sends `email_verified`: with the `email` scope the ID token has `email` and
    `email_verified` (Google, "OpenID Connect"; its discovery document lists the claim). Its example
    gives the value as the string `"true"`, which R-4.5.25 accepts. Google's web clients have a
    secret; its discovery document offers `client_secret_basic` and S256. Confirmed.
  - Cognito: the `email` scope grants `email` and `email_verified`, and a pool user's ID token carries
    it. A federated user's mapped email is unverified unless the provider's `email_verified` is mapped
    too (AWS, "Mapping IdP attributes to profiles and tokens"). App clients can be public, without a
    secret. Confirmed.
  - Entra ID: `xms_edov` is an optional claim, a boolean saying whether the email's domain owner is
    verified, sent only with `email` (Microsoft, "Optional claims reference"). Entra's discovery
    document lists no `email_verified`. Daniel decided on 2026-12-22 that `xms_edov` counts as a
    verified email when `email_verified` is absent (docs/decisions/2026-12-22-an-id-token-without-email-verified-counts-its-email-as-verif.md);
    task auth/09 built it.
- **Manual check against Cognito, 2026-12-23,** by Daniel, with crmd from this branch (`scripts/try.sh`)
  and an app client in the staff user pool (`eu-west-1_VVPQl3CpK`, client `salescraft-local`):
  - set up the provider, linked the owner with the test sign-in, switched to `oidc`: worked;
  - a newcomer (a Cognito user federated from Google) joined on their first sign-in: worked;
  - refused as they should be: a Cognito user whose email the pool had not verified, and one outside the
    allowed domains.
  - Not repeated by hand: blocking, letting back in and switching back, which the browser journeys
    cover.
  - **Google directly was not checked:** Daniel's decision, 2026-12-23, Cognito only.
  - What it showed, kept as a proposal (docs/proposals/oidc-setup.md): a link accepts a login with
    another email (the demo owner was linked to `e2e@example.com`), admins can change the client secret
    in `oidc` mode, and setting up a single self-hosted workspace in the app is laborious.
