# Assumptions: Sign in with an OpenID Connect provider instead of passwords

Proposal: [docs/proposals/auth.md](../proposals/auth.md) · its tasks: `discipline tasks list --proposal auth`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. Which addresses does CRM_OIDC_PRIVATE_ISSUERS=on let crmd reach?** — built (task auth/01 · server/internal/publicfetch/fetch.go (PrivateAddress); docs/SPEC.md R-4.5.22 (a1))
  The proposal says 'a provider on a private network'. Link-local stays refused because the cloud metadata service lives there.
  - [x] Private networks (RFC 1918, unique local IPv6), the shared address space 100.64.0.0/10 and loopback; never link-local (169.254.169.254 metadata), multicast or other special blocks _(recommended, built)_
  - [ ] Every address
  - [ ] Private networks only, without loopback or 100.64.0.0/10
  - [ ] Other:

- [ ] **A2. Does oidc_provider.set replace the whole provider, so an omitted allowedDomains or newcomerAccess becomes 'none'?** — built (task auth/01 · server/internal/oidc/provider.go (SetProviderInput); docs/SPEC.md R-4.5.19 (a2))
  The brief settles 'omitted keeps' only for clientSecret.
  - [x] Yes, the whole provider is replaced; only an omitted clientSecret keeps the stored value _(recommended, built)_
  - [ ] An omitted field keeps the stored value
  - [ ] Other:

- [ ] **A3. How are allowed email domains normalised?** — built (task auth/01 · server/internal/oidc/provider.go (normaliseDomains); docs/SPEC.md R-4.5.19 (a3))
  The brief says only 'lower-cased and validated'.
  - [x] As organisation domains are (contact.NormaliseDomain): lower case, IDN as A-label, a leading www. dropped; addresses and URLs refused _(recommended, built)_
  - [ ] Lower case only, exactly as typed, no www. stripping or IDN mapping
  - [ ] Other:

- [ ] **A4. What are the limits of the provider's fields?** — built (task auth/01 · server/internal/oidc/provider.go, server/migrations/00031_oidc_providers.sql; docs/SPEC.md R-4.5.19 (a4))
  Only the display name's length is settled by the proposal.
  - [x] Display name 1-60 (given); issuer up to 2048; client id up to 255; client secret up to 512 without control characters; up to 50 domains; up to 100 newcomer lines; discovery documents up to 64 KiB _(recommended, built)_
  - [ ] Other limits
  - [ ] Other:

- [ ] **A5. In oidc mode, what can still change besides issuer and clientId?** — built (task auth/01 · server/internal/oidc/provider.go (set); docs/SPEC.md R-4.5.19 (a5))
  The brief refuses only issuer and clientId changes. A secret must stay changeable so it can be re-entered after a CRM_SESSION_KEY change.
  - [x] Name, secret (setting a new one or clearing it), domains and newcomer lines all change _(recommended, built)_
  - [ ] Clearing the client secret is also refused with 409 sign_in_mode_oidc
  - [ ] Other:

- [ ] **A6. What does secretReadable say when no secret is stored?** — built (task auth/01 · server/internal/oidc/provider.go (providerFrom); docs/SPEC.md R-4.5.21 (a6))
  The brief defines it only as 'false when it no longer opens under the current key'.
  - [x] false: the server can read a secret only when one is stored and it opens _(recommended, built)_
  - [ ] true: there is nothing unreadable
  - [ ] Other:

- [ ] **A7. What does oidc_provider.set's event record about the secret?** — built (task auth/01 · server/internal/oidc/provider.go (EventArguments); docs/SPEC.md R-4.5.21 (a7))
  Events must never hold the secret, but recording that it changed is a useful audit trail.
  - [x] clientSecret: "kept" | "set" | "cleared" _(recommended, built)_
  - [ ] Nothing about the secret at all
  - [ ] Other:

- [ ] **A8. How does GET /v1/auth/methods show a workspace without a provider, and does it name the provider in password mode?** — built (task auth/01 · server/internal/auth/methods.go; docs/SPEC.md R-4.5.23 (a8))
  The brief writes `oidc: {displayName} | null`. Huma panics on nullable for a $ref field, and the codebase's convention is absent. The settings query's `provider` is likewise absent when there is none.
  - [x] oidc absent (not null), and named whenever a provider is set, in either mode _(recommended, built)_
  - [ ] oidc: null (needs a hand-written schema, since huma cannot describe a nullable object), and only in oidc mode
  - [ ] Other:

- [ ] **A9. Is a `signin` start refused right away in password mode?** — built (task auth/02 · server/internal/oidc/flow.go (Start); docs/SPEC.md R-4.5.24 (a9))
  The brief says signin works only in oidc mode and lists password_mode as a redirect code, but doesn't say where it is refused. Refusing at the start spares a pointless trip to the provider.
  - [x] Yes: POST /v1/auth/oidc/start answers 403 password_mode, and the callback also refuses (redirect ?error=password_mode) _(recommended, built)_
  - [ ] Only the callback refuses, after the person has signed in at the provider
  - [ ] Other:

- [ ] **A10. How far may the ID token's iat be from now?** — built (task auth/02 · server/internal/oidc/flow.go (checkToken); docs/SPEC.md R-4.5.25 (a10))
  The brief says to verify iat but gives no window; go-oidc itself checks only exp.
  - [x] At most 5 minutes in the future and at most 15 minutes old (the 10-minute state lifetime plus 5 minutes of clock skew) _(recommended, built)_
  - [ ] No iat check beyond what go-oidc does
  - [ ] Another window
  - [ ] Other:

- [ ] **A11. Does an email_verified sent as the string "true" count as verified?** — built (task auth/02 · server/internal/oidc/flow.go (checkToken); docs/SPEC.md R-4.5.25 (a11))
  The brief only says email_verified must be true.
  - [x] Yes: the boolean true or the string "true" (some providers send a string) _(recommended, built)_
  - [ ] Only the JSON boolean true
  - [ ] Other:

- [ ] **A12. Which signature algorithms are accepted for ID tokens?** — built (task auth/02 · server/internal/oidc/keys.go, flow.go (verify); docs/SPEC.md R-4.5.26 (a12))
  The spec doesn't name algorithms; go-oidc's default is RS256 only unless it is told the list.
  - [x] Those the provider's discovery document lists that go-jose supports (RS256 when the document lists none) _(recommended, built)_
  - [ ] A fixed allow-list such as RS256 and ES256 only
  - [ ] Other:

- [ ] **A13. Do allowed domains also match subdomains?** — built (task auth/02 · server/internal/oidc/decide.go (emailRefusal); docs/SPEC.md R-4.5.27 (a13))
  The brief says 'the domain allowed when the list is not empty' without saying whether subdomains count.
  - [x] No: an exact match after normalising as organisation domains are (R-4.5.19) _(recommended, built)_
  - [ ] Yes: sub.one.test matches one.test
  - [ ] Other:

- [ ] **A14. What happens when the email belongs to a user who is already linked to another subject at this issuer?** — built (task auth/02 · server/internal/oidc/decide.go; docs/SPEC.md R-4.5.27 (a14))
  The unique (user_id, issuer) constraint allows one subject per user and issuer. A second subject with the same email is most likely a recreated or different account at the provider.
  - [x] Refused as oidc_not_allowed: the identity isn't linked and nobody is signed in _(recommended, built)_
  - [ ] Sign in that user anyway and replace their linked subject
  - [ ] Other:

- [ ] **A15. Does a sign-in fill in the name of an existing user whose name is blank?** — built (task auth/02 · server/internal/oidc/join.go (joiningUser); docs/SPEC.md R-4.5.27 (a15))
  The brief sets the name only when the user is created; users created by invite can have blank names.
  - [x] Yes, only a blank name, from name or given_name + family_name; never overwrites a name _(recommended, built)_
  - [ ] Never touch an existing user's name
  - [ ] Other:

- [ ] **A16. Which invite applies when several open invites exist for the same email?** — built (task auth/02 · server/internal/store/queries/auth.sql (GetOpenInviteByEmail), server/internal/oidc/join.go; docs/SPEC.md R-4.5.27 (a16))
  The brief says 'from an open invite for the email'.
  - [x] The newest open (not accepted, not revoked, not expired) invite; it is marked accepted _(recommended, built)_
  - [ ] Refuse until there is only one
  - [ ] The oldest
  - [ ] Other:

- [ ] **A17. Linking a second identity at the same issuer: refuse or replace?** — built (task auth/02 · server/internal/auth/identity.go, server/internal/oidc/decide.go (decideLink); docs/SPEC.md R-4.5.27 (a17))
  The brief only names identity_taken; the table's unique (user_id, issuer) forces a choice.
  - [x] Refuse with 409 identity_already_linked; linking the same identity again is a no-op _(recommended, built)_
  - [ ] Replace the user's linked subject at that issuer
  - [ ] Other:

- [ ] **A18. Where does the callback send the browser for a link, and which codes can appear in the redirect?** — built (task auth/02 · server/internal/oidc/flow.go (finish); docs/SPEC.md R-4.5.28 (a18))
  The brief says 'to the app, or /login?error=<code>' and lists four codes. The web pages that read these query parameters are not built yet (web/ isn't in this task's paths).
  - [x] Link: /settings/sign-in?linked=1 on success, /settings/sign-in?error=<code> on failure (identity_taken, identity_already_linked, ...); sign-in refusals: /login?error=<code>, with too_many_attempts added to the brief's four codes _(recommended, built)_
  - [ ] Send links to /login too, and use only the brief's four codes
  - [ ] Other:

- [ ] **A19. Should one workspace's provider be able to bind a global user who belongs to other workspaces, by verified email alone?** — built (server/migrations/00032_oidc_sign_in.sql:10)
  Review (security): Users and user_identities are global, and R-4.5.27 has a verified email that matches an existing user 'sign in, or join, and the identity is linked to them'. Each workspace's owners and admins choose its provider, and any public issuer passes (R-4.5.22), including one they run themselves. Scenario on a multi-workspace instance: the owner of workspace B points B at their own IdP, which asserts email alice@corp.example with email_verified true. Alice is a member of workspace A only. On the callback in B, GetIdentityUser finds nothing and GetUserByEmail finds Alice's global user. membership.join makes her a member of B and fills her global name if it is blank, (evil-issuer, sub) is linked to her user, and B's owner holds a session as Alice in B. From there they can act as Alice in B (events attributed to her user id) and change her global locale (user.set_locale), which changes the language of her emails from A. Nothing in workspace A's data is exposed, because sessions and RLS stay per workspace. Still, a tenant's admin can impersonate and alter another tenant's member. The proposal discusses nOAuth for a single provider (§2), but not a provider chosen by another tenant. This is a gap in the spec, not a defect.
  - [x] Option 2, the more restrictive one, which can be loosened later. In decide.go, treat an email match with a user who is neither a member nor invited here as oidc_not_allowed. Newcomers with an unknown email still join. State the rule in R-4.5.27 and record it in docs/assumptions/auth.md. _(recommended, built)_
  - [ ] Current: any workspace's provider matches an existing global user by verified email, and they sign in or join (R-4.5.27 as written)
  - [ ] Match by email only a user who is already a member of this workspace or has an open invite to it. Any other existing user is refused (oidc_not_allowed) until invited, or until they link while signed in (purpose link)
  - [ ] Keep matching any user, but never change global user fields (name, locale) from a workspace whose membership was created by its provider
  - [ ] Other:
  <!-- review: {"file": "server/migrations/00032_oidc_sign_in.sql", "lens": "security", "title": "Should one workspace's provider be able to bind a global user who belongs to other workspaces, by verified email alone?", "unit": "server-store"} -->

- [ ] **A20. One workspace's provider can link an identity to, and join, a user who belongs only to other workspaces** — built (server/internal/oidc/decide.go:140)
  Review (security): Users and user_identities are global, and each workspace's owners and admins choose its provider. In flow.go:466, facts() looks the token's email up across all users. Decide (decide.go:140) then answers Join with LinkIdentity for an existing user who is not a member of this workspace and has no identity at this issuer. So the owner of workspace A can point A at an IdP they run (a public https issuer is accepted) and switch A to oidc. That IdP issues an ID token with email=victim@corp.example and email_verified=true. Here victim@corp.example is a member of workspace B only and was never invited to A. Signing in at A creates a membership in A for the victim's real user, links the attacker's (issuer, sub) to that user for good, and gives the attacker a session as the victim in A. Every event there is attributed to the victim. From that session, account-level commands change the victim's global account (user.set_locale; a blank name gets filled), and the victim shows up in A's member list. The proposal's nOAuth discussion (§2) covers an untrustworthy email_verified. It does not cover a provider chosen by another tenant vouching for a global user, and no decision covers it either. Workspaces are created only by the operator (R-3.1.1), which limits who can do this but does not stop it.
  - [x] Build option 2, the more restrictive one, which can be loosened later. In Decide, an EmailUser who is not a member (EmailUserMember false) is refused with oidc_not_allowed unless an open invite for the email exists in this workspace. Add `Invited` to Facts, read it in facts(), and cover it in TestDecide, TestDecideProperties and a Keycloak flow test with a user who is a member of another workspace. Note it in docs/assumptions/auth.md and R-4.5.27. _(recommended, built)_
  - [ ] Current: any user with the verified email joins and is linked, whether or not they have anything to do with this workspace
  - [ ] Link an existing user by email only when they are already a member of this workspace or have an open invite here (the invite email tells them). Anyone else whose email already has an account is refused with oidc_not_allowed
  - [ ] Before linking an existing non-member user, ask them to confirm by a one-time link sent to their email
  - [ ] Other:
  <!-- review: {"file": "server/internal/oidc/decide.go", "lens": "security", "title": "One workspace's provider can link an identity to, and join, a user who belongs only to other workspaces", "unit": "server-core"} -->

- [ ] **A21. Is a provider whose discovery document names an endpoint that is not an https URL refused?** — built (task auth/02 · server/internal/oidc/discovery.go (checkEndpoints); docs/SPEC.md R-4.5.19, R-4.5.24, R-4.5.25)
  The spec requires an https issuer but says nothing about the endpoints its document names. OpenID Connect Discovery requires https; a plain http token endpoint would carry the code and the client secret in clear.
  - [x] Refuse it: oidc_provider.set answers 422 oidc_issuer_unreachable naming the field (authorization_endpoint, token_endpoint or jwks_uri; a missing one too), and start and callback answer 503 oidc_unavailable _(recommended, built)_
  - [ ] Accept any endpoint the document names
  - [ ] Accept http endpoints only when CRM_OIDC_PRIVATE_ISSUERS=on
  - [ ] Other:

- [ ] **A22. The provider's endpoints are used whatever their scheme: Start answers a javascript: or http: authorization URL, and keys and the code exchange may go over plain http** — built (server/internal/oidc/flow.go:166)
  Review (security): R-4.5.19 names two 422 codes for oidc_provider.set: oidc_issuer_mismatch and oidc_issuer_unreachable. It says nothing about a discovery document that is readable but gives an authorization_endpoint, token_endpoint or jwks_uri that is no https URL (or none at all), which OpenID Connect Discovery 1.0 §3 forbids. The code the admin gets for such a document is not settled.
  - [x] Refuse it as 422 oidc_issuer_unreachable, with a detail naming the field ('the discovery document of <issuer> gives a jwks_uri that is no https URL'). In the flow it is 503 / oidc_unavailable _(recommended, built)_
  - [ ] Add a new code, 422 oidc_issuer_insecure, to the contract and to the settings page
  - [ ] Accept the document and check only the authorization endpoint at start
  - [ ] Other:
  <!-- review: {"file": "server/internal/oidc/flow.go", "lens": "security", "title": "The provider's endpoints are used whatever their scheme: Start answers a javascript: or http: authorization URL, and keys and the code exchange may go over plain http", "unit": "server-core"} -->

- [ ] **A23. When an owner switches to oidc, which password sessions of theirs are kept, and how long do they last?** — built (task auth/03 · server/internal/oidc/mode.go (setSignInMode, DeleteWorkspacePasswordSessions); docs/SPEC.md R-4.5.31 (#a23))
  The brief says 'except the acting one' and the proposal says 'except the owner's'. The command can't tell which session it runs from, and the schema can't give a password session a fixed end. Should be listed as docs/assumptions/auth.md A23.
  - [x] All of the switching owner's password sessions in that workspace are kept, sliding for 30 days like any password session (R-4.5.4) _(recommended, built)_
  - [ ] Only the one session the switch was made from (the command doesn't know it today; it would need the session on the command's actor, in server/internal/command)
  - [ ] Kept, but ending 24 hours after the switch like a provider session (needs a migration: sessions_absolute_end allows a fixed end only for method oidc)
  - [ ] None kept: the owner signs in with the provider straight away
  - [ ] Other:

- [ ] **A24. What does switching to the mode the workspace already has do?** — built (task auth/03 · server/internal/oidc/mode.go (setSignInMode); docs/SPEC.md R-4.5.31 (#a24))
  The brief doesn't cover it. Re-running a switch to oidc would end the other owners' kept sessions. Should be listed as docs/assumptions/auth.md A24.
  - [x] Nothing: no new version, no sessions ended, no provider or link check; the command still answers and writes its event _(recommended, built)_
  - [ ] Refuse it with 409
  - [ ] Run the full switch again (checks, version bump, and in oidc mode end the password sessions again, including another owner's kept ones)
  - [ ] Other:

- [ ] **A25. The reset and set-password pages have no message for the new 403 password_signin_disabled, and task auth/05 does not plan one** — built (web/src/features/auth/SetPassword.tsx:49)
  Review (contracts): R-4.5.32 settles that a reset or set-password link is refused with 403 password_signin_disabled in oidc mode, and that a new reset request sends nothing there. It does not say what way on the reset and set-password pages offer after that refusal.
  - [x] Replace the 'Request a new link' link with 'Go to sign in' (/login) once the refusal arrives; the message says the workspace no longer uses passwords and to sign in with its identity provider _(recommended, built)_
  - [ ] Keep 'Request a new link' and add 'Go to sign in' next to it
  - [ ] Show only the message, with no sign-in link
  - [ ] Other:
  <!-- review: {"file": "web/src/features/auth/SetPassword.tsx", "lens": "contracts", "title": "The reset and set-password pages have no message for the new 403 password_signin_disabled, and task auth/05 does not plan one", "unit": "web"} -->

- [ ] **A26. Does membership.remove take a reason for the block, and what are its limits?** — built (task auth/04 · server/internal/workspace/membership.go (RemoveMembershipInput), block.go (checkBlockReason); docs/SPEC.md R-4.5.34 (#a26))
  The brief gives blocked_members an optional `reason` but no command input that fills it.
  - [x] An optional `reason`, trimmed, up to 500 characters (422 invalid_input beyond). Kept only with a block in oidc mode; ignored with passwords. _(recommended, built)_
  - [ ] No reason input: the column stays empty until the web asks for one
  - [ ] A required reason in oidc mode
  - [ ] Other:

- [ ] **A27. Which actions lift a block: only membership.unblock, and invites in oidc mode?** — built (task auth/04 · server/internal/auth/invite.go (createInvite), server/internal/workspace/join.go (Join); docs/SPEC.md R-4.5.34, R-4.5.35 (#a27))
  A block outlives a switch back to passwords. Without this, someone could be re-invited or join while blocked, and their provider sign-in would be refused after a later switch to oidc.
  - [x] Also invites in either mode, and any way of becoming a member (invite.accept, membership.join), so a member is never blocked _(recommended, built)_
  - [ ] Only membership.unblock and invite.create in oidc mode
  - [ ] Only membership.unblock
  - [ ] Other:

- [ ] **A28. Does revoking the invite that lifted a block block the person again?** — built (task auth/04 · server/internal/auth/invite.go (revokeInvite unchanged); docs/SPEC.md R-4.5.35 (#a28))
  The proposal says an invite unblocks the person, and says nothing about revoking it.
  - [x] No: the block stays lifted, and they can rejoin as a newcomer _(recommended, built)_
  - [ ] Yes: revoking restores the block (it would need to remember the block it lifted)
  - [ ] Other:

- [ ] **A29. What does the invite email say in oidc mode, and where does it point?** — built (task auth/04 · server/internal/i18n/locales/*.json (invite.body.oidc), server/internal/auth/invite.go (sendInvite); docs/SPEC.md R-4.5.35 (#a29))
  The brief says 'sign in with <name> at <workspace URL>' and no token. The invite's role and access apply only while it is open (7 days), so the email says when it expires.
  - [x] Sign in with <provider> at the workspace's origin (https://<slug>.<base> or CRM_PUBLIC_URL); no password needed; the invitation expires in 7 days _(recommended, built)_
  - [ ] Link straight to <origin>/login
  - [ ] Leave out the 7-day expiry
  - [ ] Other:

- [ ] **A30. How is GET /v1/members/blocked ordered, and how do the optional fields look?** — built (task auth/04 · server/internal/store/queries/memberships.sql (ListBlockedMembers), server/internal/workspace/block.go (BlockedMember); docs/SPEC.md R-4.5.34 (#a30))
  The brief fixes the fields but not their order or how a missing value looks. Absent optional fields follow the repo's convention (for example an invite's revokedAt).
  - [x] Newest block first; `blockedBy` and `reason` absent when empty (crmd itself removed them, or no reason was given) _(recommended, built)_
  - [ ] Ordered by name; `blockedBy` and `reason` returned as null
  - [ ] Other:

- [ ] **A31. Can someone let back in who never signed in with the provider (no linked identity) rejoin without an invite?** — built (task auth/04 · server/internal/oidc/decide.go (Decide, unchanged); docs/SPEC.md R-4.5.34 (#a31))
  The brief says an unblocked person rejoins as a newcomer. That holds for anyone who signed in with the provider before being removed. A member from the password era who never linked an identity hits A19's rule, which is still open with Daniel.
  - [x] No, as built under A19's rule: an existing user found only by email joins only with an open invite here, so they need an invite _(recommended, built)_
  - [ ] Yes: unblocking counts as permission to rejoin by email
  - [ ] Other:

- [ ] **A32. An invite sent in oidc mode has no usable link after the workspace switches back to passwords** — built (server/internal/auth/invite.go:164)
  Review (behaviour): In oidc mode, sendInvite emails the workspace's origin and no token (R-4.5.35), and the stored token hash is never shown to anyone. Suppose an owner then switches the workspace back to password mode (always allowed, R-4.5.31). The invite still appears as open in GET /v1/invites for up to 7 days. The invitee follows their email to a password sign-in page, but they have no password, no accept link, and no way to accept the invite. R-4.5.32 says that once switched back 'every route works again, links issued before the switch too while they last'. An oidc-mode invite issued no link, and neither the spec nor a decision says what happens to it. The same applies when a switch commits while invite.create is running, because createInvite reads the mode without the share lock. The reverse case works: an invite sent in password mode is still usable through membership.join after a switch to oidc.
  - [x] Keep the current behaviour (an oidc-mode invite cannot be accepted after a switch back to passwords, and admins revoke it and invite again). State this in R-4.5.32/R-4.5.35 and list it as an assumption. This is the most restrictive option and can be changed later. _(recommended, built)_
  - [ ] As built: the invite stays open but cannot be accepted with a password after a switch back; admins revoke it and invite again (document this in R-4.5.32/R-4.5.35)
  - [ ] On a switch to password, re-send each open oidc-mode invite with a fresh token and an accept link
  - [ ] Have the oidc-mode email also carry the accept link, refused while in oidc mode and usable after a switch back (contradicts assumption a29's 'carries no token')
  - [ ] Other:
  <!-- review: {"file": "server/internal/auth/invite.go", "lens": "behaviour", "title": "An invite sent in oidc mode has no usable link after the workspace switches back to passwords", "unit": "server-auth"} -->

## Settled
