# Assumptions: Foundation (server, web, tenancy, auth, command layer)

Proposal: [docs/proposals/foundation.md](../proposals/foundation.md) · its tasks: `discipline tasks list --proposal foundation`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A8. How does crmd get the migration owner's credentials, given that the app connects as crm_app?** — built (task foundation/02 · server/internal/config/config.go (EnvDatabaseOwner, LoadDatabaseOwnerURL); docs/SPEC.md §4.6 configuration table)
  The brief requires two roles and migrations on `crmd serve` start, but names only CRM_DATABASE_URL. SET ROLE would let any SQL running in the app RESET ROLE back to the table owner.
  - [x] A second required variable, CRM_DATABASE_OWNER_URL, used only to migrate; CRM_DATABASE_URL is the crm_app connection _(recommended, built)_
  - [ ] One owner URL, with crmd switching to crm_app by SET ROLE on each connection
  - [ ] One owner URL plus a crm_app password variable; crmd builds the app URL itself
  - [ ] Other:

- [ ] **A9. Who creates the crm_app role?** — built (task foundation/02 · server/migrations/00001_workspaces.sql (the DO block); docs/SPEC.md §4.4 Roles)
  Roles belong to the whole cluster and carry a password. Task 07's Compose setup must then create crm_app, e.g. in a Postgres init script.
  - [x] The deployment creates it (LOGIN, NOSUPERUSER, NOBYPASSRLS, with a password) before the first migration; migration 1 only checks it and fails if it is missing or exempt from RLS _(recommended, built)_
  - [ ] Migration 1 creates it if missing (the owner then needs CREATEROLE)
  - [ ] crmd creates it, or sets its password, from CRM_DATABASE_URL at every start
  - [ ] Other:

- [ ] **A10. Which values may workspaces.default_locale take?** — built (task foundation/02 · server/migrations/00001_workspaces.sql; docs/SPEC.md §4.4 Workspaces)
  The brief names the column but not its domain. Adding a locale later then needs a migration.
  - [x] One of the 12 locales of §5.2, enforced by a CHECK constraint, default en-US _(recommended, built)_
  - [ ] Any non-empty text, validated in Go
  - [ ] Other:

- [ ] **A11. May the app role delete workspaces?** — built (task foundation/02 · server/migrations/00001_workspaces.sql (GRANT); docs/SPEC.md §4.4 Workspaces)
  No workspace deletion is specified. It can be granted in a later migration when deletion (and what happens to the workspace's data) is designed.
  - [x] No: crm_app gets SELECT, INSERT and UPDATE on workspaces only _(recommended, built)_
  - [ ] Yes: grant DELETE too
  - [ ] Other:

- [ ] **A12. What is an idempotency key scoped to, and what happens when the same key comes with another command?** — built (task foundation/03 · server/internal/command/idempotency.go (lookupKey); server/migrations/00002_events.sql (primary key); docs/SPEC.md §3.12 (#a12))
  The brief says same actor + key + command replays and same key with different input is 409. It does not say what reusing a key for another command does. Stripe-style: a key names one request.
  - [x] Scoped to the actor (kind and id) within the workspace; the same key with another input or another command is 409 idempotency_key_reused _(recommended, built)_
  - [ ] Scoped to actor + key + command: the same key used for two different commands gives two independent results
  - [ ] Other:

- [ ] **A13. What may crmd itself (actor kind system, for operator commands such as create-workspace) do?** — built (task foundation/03 · server/internal/command/permission.go (Allowed), actor.go (CanAccessLine); docs/SPEC.md §3.12 (#a13))
  The brief defines the system actor kind but §2 has no column for it. Operator commands run on the server by someone with shell access.
  - [x] Every permission and every business line, with no role _(recommended, built)_
  - [ ] A role given by the operator command, checked like a person's
  - [ ] Other:

- [ ] **A14. How does a client send the record version it read (optimistic concurrency)?** — built (task foundation/03 · server/internal/httpapi/commands.go (options, ParseVersionTag); docs/SPEC.md §3.12 (#a14))
  The brief puts the expected version in the run options, not in the input. The HTTP shape is visible to API users and agents.
  - [x] The If-Match header with the version as an entity tag ("3"; a bare 3 is accepted too) _(recommended, built)_
  - [ ] A version field in each command's JSON input
  - [ ] Other:

- [ ] **A15. Is a failed command's outcome stored under its idempotency key?** — built (task foundation/03 · server/internal/command/layer.go (inTx), idempotency.go; docs/SPEC.md §3.12 (#a15))
  Spec §3.12 only says keys are accepted. Storing failures would answer a retry after a transient failure with that failure for a day.
  - [x] No: only successful results are stored, so a retry after any failure runs again _(recommended, built)_
  - [ ] Yes: expected failures (4xx) are stored and replayed for 24 h, as Stripe does
  - [ ] Other:

- [ ] **A16. Which HTTP status does invalid input get?** — built (task foundation/03 · server/internal/httpapi/commands.go (statusOf, fail); docs/SPEC.md §5.3 (#a16))
  Spec §5.3 requires problem+json with stable codes but no statuses. huma's own convention is 422 for validation.
  - [x] 422 invalid_input with every reason (errors: [{location, message}]); malformed JSON or headers 400; bodies over 1 MiB 413 _(recommended, built)_
  - [ ] 400 for every input or request problem
  - [ ] Other:

- [ ] **A17. Does a replay under an idempotency key return a secret a command issued (a token, an invite link)?** — built (task foundation/03 · server/internal/command/command.go (EventResult), layer.go (encodeRecord); docs/SPEC.md §3.12)
  Spec §3.12 says event rows record the output and a replay gets the first result again, but says nothing of outputs holding secrets. Keeping the secret would store it in the database for 24 hours.
  - [x] No: the event and the key keep the output with its secrets removed (EventResult); the caller gets the secret once and a replay returns the kept form _(recommended, built)_
  - [ ] Yes: the key's stored result keeps the full output, encrypted, for its 24 hours
  - [ ] Other:

- [ ] **A18. A command's output goes to the append-only event log and to idempotency_keys in clear, with no way to keep secrets out** — built (server/internal/command/layer.go:258)
  Review (security): encodeRecord only lets the input hide secrets (EventArguments). The output is always marshalled into events.result, which crm_app can only INSERT and SELECT, never delete, and into idempotency_keys.result for 24 h. SPEC §3.12 says events record 'the output'. SPEC §4.5 says 'API tokens: shown once, stored hashed', and foundation/05 adds invite and session tokens. The first command that returns a freshly issued token (agents' API tokens in v0.1.0, or an invite link) would leave the plaintext secret in the audit log permanently, readable by anyone who can read events and later by the analysis tools. The spec contradicts itself on this, and once a command ships, the rows it wrote cannot be cleaned up through the app role.
  - [x] Add an output-side counterpart to EventArguments (for example EventResult() any) and use it in encodeRecord for events.result and idempotency_keys.result. Document in SPEC §3.12 that a replay of a secret-issuing command returns the redacted form. Do this before the first token-issuing command lands. _(recommended, built)_
  - [ ] Current: the event and the idempotency key always store the full output
  - [ ] Add an EventResult interface on outputs, mirroring EventArguments, that both the event and the idempotency key store instead; a replay of such a command returns the redacted output
  - [ ] Refuse idempotency keys, or store no result, for commands whose output declares secrets, and keep only the redacted output in the event
  - [ ] Other:
  <!-- review: {"file": "server/internal/command/layer.go", "lens": "security", "title": "A command's output goes to the append-only event log and to idempotency_keys in clear, with no way to keep secrets out", "unit": "server-core"} -->

- [ ] **A19. Must business line names be unique within a workspace?** — built (task foundation/04 · server/migrations/00003_members.sql (business_lines_name index); server/internal/workspace/commands.go; docs/SPEC.md §2 (#a19))
  The spec gives a line only a name. Two lines both called "Consulting" would be confusing in the line switcher.
  - [x] Unique per workspace, ignoring case (409 business_line_name_taken) _(recommended, built)_
  - [ ] Unique only with exactly the same case
  - [ ] Not unique
  - [ ] Other:

- [ ] **A20. What does removing a member do to the membership row?** — built (task foundation/04 · server/internal/workspace/membership.go (removeMembership); docs/SPEC.md R-2.4 (#a20))
  The spec's soft-delete rule is about user-facing CRM records. A membership is access, not CRM data.
  - [x] Delete the membership and its chosen lines; the event records the removal; the user and their past actions stay _(recommended, built)_
  - [ ] Soft-delete the membership, so it can be restored
  - [ ] Other:

- [ ] **A21. Who may read a workspace's member list (emails, roles, line access)?** — built (task foundation/04 · server/internal/workspace/queries.go (Reader.Members); docs/SPEC.md §2 (#a21))
  People and agents need the team list to assign owners to deals. The list shows colleagues' email addresses.
  - [x] Every member and agent of the workspace _(recommended, built)_
  - [ ] Only owners and admins
  - [ ] Members, but not agents
  - [ ] Other:

- [ ] **A22. When an owner or admin is made a member, what line access do they keep?** — built (task foundation/04 · server/internal/workspace/membership.go (setRole); docs/SPEC.md R-2.2 (#a22))
  Owners and admins always have all lines, so there is no earlier chosen set to go back to.
  - [x] All lines, until an admin changes their access _(recommended, built)_
  - [ ] No lines until access is chosen
  - [ ] The role change must also say the new access
  - [ ] Other:

- [ ] **A23. What does a command answer when it names a record in a line the actor cannot access?** — built (task foundation/04 · server/internal/workspace/queries.go (Visible); docs/SPEC.md R-2.6 (#a23))
  The spec says records in other lines are hidden. A 404 does not reveal that the record exists. Naming a line directly in the input stays 403.
  - [x] 404 <thing>_not_found, as if the record did not exist (workspace.Visible) _(recommended, built)_
  - [ ] 403 business_line_forbidden
  - [ ] Other:

- [ ] **A24. Are the workspace queries exposed over REST in this task?** — built (task foundation/04 · server/internal/workspace/queries.go; docs/SPEC.md §2 (#a24))
  No query adapter exists yet, and every request is refused as unauthenticated until task 05.
  - [x] No: a Go query layer (workspace.Reader) now; GET routes come with sign-in and the web app (tasks 05/06) _(recommended, built)_
  - [ ] Add resource-style GET routes under /v1 now
  - [ ] Other:

- [ ] **A25. Can create-workspace set the owner's name, and what happens when the owner is an existing user?** — built (task foundation/04 · server/cmd/crmd/main.go (createWorkspace); server/internal/workspace/create.go; docs/SPEC.md R-3.1.1 (#a25))
  The brief lists only --slug, --name and --owner-email. The users table has a name column.
  - [x] Optional --owner-name for new users; an existing user keeps their name, and gets no link if they already have a password _(recommended, built)_
  - [ ] No name flag; names are set when the password is set
  - [ ] Other:

- [ ] **A26. What are the login and reset rate limits, and where are they counted?** — built (task foundation/05 · server/internal/auth/ratelimit.go, docs/SPEC.md R-4.5.7 (#a26))
  The brief asks for per-IP and per-email limits but gives no numbers. The deployment is a single instance.
  - [x] In memory per crmd process, fixed windows: login 50 attempts per IP per 15 min and 10 failed attempts per email per 15 min; reset 20 per IP per hour and 5 per email per hour _(recommended, built)_
  - [ ] Stored in Postgres so several instances share the counts
  - [ ] Different numbers
  - [ ] Other:

- [ ] **A27. Which client address do the rate limits use?** — built (task foundation/05 · server/internal/httpapi/auth.go ClientIP, R-4.5.7 (#a27))
  crmd runs behind the shared Caddy. Earlier X-Forwarded-For entries can be spoofed by the client.
  - [x] The last X-Forwarded-For entry (the one the shared Caddy appends), else the connection's peer _(recommended, built)_
  - [ ] The first X-Forwarded-For entry
  - [ ] Always the peer address
  - [ ] Other:

- [ ] **A28. Are cookies always Secure in hosted mode, and do they take the __Host- prefix?** — built (task foundation/05 · server/internal/auth/token.go, R-4.5.3 (#a28))
  Hosted workspaces are always served over HTTPS. The prefix stops sibling subdomains from setting or shadowing the cookies.
  - [x] Secure, with names __Host-crm_session and __Host-crm_csrf, except when links are http:// (local self-hosting), where they are plain crm_session and crm_csrf _(recommended, built)_
  - [ ] Always Secure, with no prefix
  - [ ] Other:

- [ ] **A29. What do email links look like?** — built (task foundation/05 · server/internal/auth/origins.go, R-4.5.10 (#a29))
  A token in the fragment never reaches server logs or Referer headers. The web app will read it from the fragment.
  - [x] <origin>/accept-invite, /reset-password or /set-password, followed by #token=<43-character token> in the URL fragment _(recommended, built)_
  - [ ] The token in a query parameter
  - [ ] Other:

- [ ] **A30. How does an invitee who already has an account with a password accept an invite?** — built (task foundation/05 · server/internal/auth/invite.go AcceptInvite, R-4.5.13 (#a30))
  Users are global and can belong to several workspaces.
  - [x] They give their existing password, which they keep; a wrong one is 401 invalid_credentials _(recommended, built)_
  - [ ] They may set a new password
  - [ ] They must sign in first
  - [ ] Other:

- [ ] **A31. Which locale does the invite email use?** — built (task foundation/05 · server/internal/auth/invite.go sendInvite, R-4.5.10 (#a31))
  The brief says the invitee's locale, but a new invitee has no locale yet.
  - [x] The invitee's own locale if they already have an account, else the workspace's default locale _(recommended, built)_
  - [ ] Always the workspace default
  - [ ] A locale chosen by the inviter
  - [ ] Other:

- [ ] **A32. What sender address do emails use?** — built (task foundation/05 · server/internal/auth/mail.go and origins.go DefaultFrom, R-4.5.14 (#a32))
  The spec names no sender.
  - [x] The `from` query parameter of CRM_SMTP_URL, else no-reply@<host the links point to> _(recommended, built)_
  - [ ] A new CRM_MAIL_FROM variable
  - [ ] Other:

- [ ] **A33. How long does the owner's set-password link from crmd admin create-workspace last?** — built (task foundation/05 · server/internal/auth/service.go SetPasswordLifetime, R-3.1.1 (#a33))
  The operator hands this link over to the owner, which can take a while.
  - [x] 7 days, single use _(recommended, built)_
  - [ ] 1 hour, like a reset link
  - [ ] No expiry
  - [ ] Other:

- [ ] **A34. Which error codes and statuses do invite and password-link failures use?** — built (task foundation/05 · server/internal/auth/service.go, docs/SPEC.md §5.3 and R-4.5.11 (#a34))
  A single code for password links reveals nothing about the link.
  - [x] 409 invite_accepted, 409 invite_revoked, 409 invite_expired, 404 invite_not_found; one 404 password_link_invalid for any unusable password link; 409 already_member _(recommended, built)_
  - [ ] Separate codes for expired and used password links
  - [ ] 410 Gone for expired invites
  - [ ] Other:

- [ ] **A35. Is there a separate permission for a person's own account actions?** — built (task foundation/05 · server/internal/command/permission.go, docs/SPEC.md §2 (#a35))
  Every change is a command and needs a permission. Agents must never act on accounts.
  - [x] A new permission `account` (sign in, sign out, accept an invite, reset or set a password) for owner, admin and member, never for agents _(recommended, built)_
  - [ ] Reuse the `data` permission
  - [ ] Other:

- [ ] **A36. Do accepting an invite and setting a password sign the person in?** — built (task foundation/05 · server/internal/httpapi/auth.go, R-4.5.6 (#a36))
  This is user-visible flow; the spec does not say.
  - [x] Yes: login, invite acceptance and password set/reset all create a session and return Me _(recommended, built)_
  - [ ] No: after accepting or resetting, the person goes to the login page
  - [ ] Other:

- [ ] **A37. What happens when the mail server refuses an invite email?** — built (task foundation/05 · server/internal/auth/invite.go, R-4.5.10 (#a37))
  There is no job queue yet.
  - [x] invite.create fails with 500 and stores nothing (the send happens inside the transaction) _(recommended, built)_
  - [ ] Store the invite anyway and retry the send later
  - [ ] Other:

- [ ] **A38. What happens to reset requests over the rate limit?** — built (task foundation/05 · server/internal/auth/reset.go RequestReset, R-4.5.15 (#a38))
  A 429 that appears only for some emails would reveal which accounts exist.
  - [x] They still get 202 but are silently dropped (no email is sent) _(recommended, built)_
  - [ ] They get 429 too_many_attempts
  - [ ] Other:

- [ ] **A40. Which sessions does a password reset or set end?** — built (task foundation/05 · server/internal/auth/reset.go password.set, R-4.5.16 (#a40))
  The password belongs to the global user, not to one workspace.
  - [x] All of the user's sessions, in every workspace, then a new session is created for the current one _(recommended, built)_
  - [ ] Only the sessions in the current workspace
  - [ ] Other:

- [ ] **A41. A password change leaves the user's other password links live, including the first owner's 7-day set-password link** — built (server/internal/auth/reset.go:218)
  Review (security): Nothing in the spec, decisions or assumptions says whether a password change should end the one-time password links issued before it. I built it so that it does: users.password_version counts password changes, each link records the count it was issued at, and SetPasswordAtVersion is an atomic check. The fix is in server/migrations/00004_auth.sql, queries/auth.sql, queries/users.sql and auth/reset.go. The user sees the effect: old set and reset links answer 404 password_link_invalid.
  - [x] Any password change, through a link or by accepting an invite, in any workspace, ends every earlier set or reset link (OWASP Forgot Password Cheat Sheet) _(recommended, built)_
  - [ ] Only the link that was used stops working; the user's other links stay live until they expire
  - [ ] Other:
  <!-- review: {"file": "server/internal/auth/reset.go", "lens": "security", "title": "A password change leaves the user's other password links live, including the first owner's 7-day set-password link", "unit": "server-tenancy-auth"} -->

- [ ] **A42. Nothing bounds concurrent argon2id hashing: each sign-in allocates 19 MiB, so a burst of logins can exhaust the VPS's memory** — built (server/internal/auth/session.go:160)
  Review (performance): The spec says nothing about what a sign-in, invite acceptance or password set should answer when every argon2id hashing slot in the process is busy. It also gives no slot count and no wait time. I built 2 x GOMAXPROCS slots (auth.Config.MaxConcurrentHashes) and a 2-second wait (DefaultHashWait, auth.Config.HashWait). After that wait the request gets 429 too_many_attempts, which is already in SPEC §5.3, and the attempt does not count against the email's limit.
  - [x] 429 too_many_attempts after a 2 s wait, with 2 x GOMAXPROCS slots _(recommended, built)_
  - [ ] 503 with a new server_busy code
  - [ ] Queue without any limit (the current behaviour, which risks running out of memory)
  - [ ] Other:
  <!-- review: {"file": "server/internal/auth/session.go", "lens": "performance", "title": "Nothing bounds concurrent argon2id hashing: each sign-in allocates 19 MiB, so a burst of logins can exhaust the VPS's memory", "unit": "server-tenancy-auth"} -->

- [ ] **A43. How does the web app read members, business lines and open invites?** — built (task foundation/06 · docs/SPEC.md §2 (Queries), server/internal/app/commands.go)
  The spec said these REST routes come with sign-in but named none, and nothing listed invites.
  - [x] New GET routes /v1/members, /v1/business-lines and /v1/invites answering objects; open invites only for owners and admins (permission members) _(recommended, built)_
  - [ ] Fold the lists into /v1/auth/me
  - [ ] Leave the members page without invites until a later task
  - [ ] Other:

- [ ] **A44. Which invites are open?** — built (task foundation/06 · docs/SPEC.md §2; server/internal/store/queries/auth.sql ListOpenInvites)
  An expired invite can no longer be accepted but still shows that the person was invited.
  - [x] Neither accepted nor revoked, expired ones included (so admins can revoke and re-invite), newest first _(recommended, built)_
  - [ ] Leave out expired invites
  - [ ] Other:

- [ ] **A45. Is the language chosen in the user menu saved on the account?** — built (task foundation/06 · docs/SPEC.md §2 account row and R-5.2.1; server/internal/auth/account.go)
  users.locale existed but no command changed it; the brief says the locale comes from the user's setting.
  - [x] Yes: new command user.set_locale (permission account, never agents) updates users.locale, which also sets the language of emails sent to the person _(recommended, built)_
  - [ ] Keep it only in this browser (localStorage)
  - [ ] Other:

- [ ] **A46. In what order is the web app's locale picked?** — built (task foundation/06 · docs/SPEC.md R-5.2.1; web/src/i18n/locales.ts)
  The brief says 'user setting, then browser'; once signed in, the browser is no longer consulted because every account has a locale (default en-US).
  - [x] Signed in: the account's locale; before sign-in: the last locale chosen on this browser, then the browser's languages (bare de is de-DE, en is en-US, en-AU/NZ/IE is en-GB, no is nb), then en-US _(recommended, built)_
  - [ ] Always prefer the browser's language over the account setting
  - [ ] Other:

- [ ] **A47. Does the business-line switcher remember its selection?** — built (task foundation/06 · docs/SPEC.md R-5.1.2; web/src/features/shell/selectedLine.tsx)
  No view is scoped by line yet, so persisting the choice can wait.
  - [x] Kept in memory while the page is open, starting at 'All lines' _(recommended, built)_
  - [ ] Saved per user on the server or in localStorage
  - [ ] Other:

- [ ] **A48. Can admins remove a member from the members page?** — built (task foundation/06 · docs/SPEC.md R-5.1.3; web/src/features/members/Members.tsx)
  The brief lists invite, change role/access and revoke invites; removal would need its own confirmation flow.
  - [x] Not offered yet: invite, change role and access, and revoke invites only _(recommended, built)_
  - [ ] Add a remove action
  - [ ] Other:

- [ ] **A49. Which words do the translations use for business line, workspace and the roles?** — built (task foundation/06 · web/src/i18n/locales/*/*.json; docs/SPEC.md R-5.2.2)
  The product's terminology per market is not settled; a native reviewer should confirm it.
  - [x] de: Arbeitsbereich and Geschäftsbereich (de-CH: Geschäftsbereich); fr: espace de travail and pôle d’activité (not activité, which French CRMs use for Activities, §3.7); similar idiomatic terms in the other locales _(recommended, built)_
  - [ ] Keep the English product terms
  - [ ] Other:

- [ ] **A50. How are languages named in the language menu?** — built (task foundation/06 · web/src/i18n/format.ts languageName; web/src/features/shell/UserMenu.tsx)
  Endonyms let a person find their language even when the UI is in a language they cannot read.
  - [x] Each in its own language (endonym, e.g. Deutsch (Schweiz)) via Intl.DisplayNames _(recommended, built)_
  - [ ] Named in the current UI language
  - [ ] Other:

- [ ] **A51. What does crmd answer for paths outside the API?** — built (task foundation/06 · docs/SPEC.md R-4.2.1; server/internal/webui/webui.go)
  Serving index.html as a script for a stale asset hides errors after a deploy.
  - [x] index.html for any GET/HEAD path outside /v1 that is not a file; 404 for a missing /assets file and for other methods; 503 when crmd was built without the web app _(recommended, built)_
  - [ ] Serve index.html for missing /assets files too
  - [ ] Other:

- [ ] **A52. Does the CSP allow inline styles?** — built (task foundation/06 · docs/SPEC.md R-4.2.3; server/internal/webui/webui.go ContentSecurityPolicy)
  The brief asks for a strict CSP; nothing in the app needs modal menus yet.
  - [x] No: style-src 'self' only, with Radix menus non-modal so they inject no <style>; revisit with a nonce when dialogs come _(recommended, built)_
  - [ ] Allow 'unsafe-inline' styles so Radix modal scroll-lock works
  - [ ] Other:

- [ ] **A53. One 'Save' of role and access runs two commands in two transactions; a failure in between leaves a demoted member with all lines** — built (web/src/api/queries.ts:166)
  Review (behaviour): useChangeMembership sends membership.change_role and then membership.change_access as separate commands. Under R-2.2, someone demoted from owner or admin keeps all lines until their access is changed. An owner demotes admin Ann to member and restricts her to line A. change_role succeeds. change_access then fails: a network drop, the tab closing, 404 business_line_not_found, or a 409 because of the per-workspace membership lock. Ann is now a member with ALL lines, which is broader access than the owner chose. The editor shows only a generic error and does not say that the role part was applied. R-5.1.3 describes one change of role and access, but neither it nor any decision says whether the two must apply atomically.
  - [x] Add one server command that sets role and access in one transaction (the more restrictive option for access). Until that exists, at least report a partial failure explicitly. _(recommended, built)_
  - [ ] Keep the two commands as now (non-atomic, partial result possible)
  - [ ] Keep two commands, but on a partial failure refetch and tell the person that the role changed while the access did not
  - [ ] Add one server command (e.g. membership.change with role and access) that applies both in one transaction, and have the editor call only that
  - [ ] Other:
  <!-- review: {"file": "web/src/api/queries.ts", "lens": "behaviour", "title": "One 'Save' of role and access runs two commands in two transactions; a failure in between leaves a demoted member with all lines", "unit": "web"} -->

- [ ] **A54. How long are nightly backups kept, and where?** — built (task foundation/07 · scripts/backup.sh; deploy/README.md section 3)
  Spec §4.6 asks only for nightly pg_dump backups with a documented restore.
  - [x] Kept 14 days by default (CRM_BACKUP_KEEP_DAYS) in a directory the operator names; copying them off the server is documented, not automated _(recommended, built)_
  - [ ] Kept 7 or 30 days
  - [ ] An off-site upload (S3 or similar) built into backup.sh
  - [ ] Other:

- [ ] **A55. Which image does deploy/compose.yml run before releases go to GHCR?** — built (task foundation/07 · deploy/compose.yml (crmd.image); deploy/.env.example)
  The GHCR repository name and owner are not settled; publishing comes with the first release (convention).
  - [x] CRM_IMAGE is required in deploy/.env with no default (`make image` builds crm:dev locally) _(recommended, built)_
  - [ ] A default of ghcr.io/<org>/crm:latest
  - [ ] Other:

- [ ] **A56. Which security headers does the Caddy site block add?** — built (task foundation/07 · deploy/caddy/crm.caddy)
  The brief says 'security headers'. crmd already sets its own CSP and headers on the web app (R-4.2.3).
  - [x] HSTS for one year with includeSubDomains, plus nosniff, Referrer-Policy no-referrer and X-Frame-Options DENY only where crmd set none; no CSP in Caddy _(recommended, built)_
  - [ ] HSTS without includeSubDomains, or with preload
  - [ ] Caddy also sets the CSP
  - [ ] Other:

- [ ] **A57. Where is the DNS-challenge provider for the wildcard certificate set?** — built (task foundation/07 · deploy/caddy/crm.caddy; deploy/README.md section 1)
  The decision on the shared Caddy requires a DNS challenge but names no provider. Setting it globally keeps the provider out of the CRM's files.
  - [x] Once, globally, in the shared Caddyfile (acme_dns); the CRM's site block names no provider _(recommended, built)_
  - [ ] Inside the CRM's site block (tls { dns <provider> ... })
  - [ ] Other:

- [ ] **A58. Does the smoke test also cover backup and restore, and is restore a script?** — built (task foundation/07 · scripts/restore.sh; scripts/smoke.sh steps 14-15)
  The brief lists the smoke steps without backup; with this, the restore the spec asks to document is actually tested.
  - [x] Yes: scripts/restore.sh --yes restores into a separate database and swaps it in, and smoke runs a backup and a restore _(recommended, built)_
  - [ ] Restore documented as manual steps only, and smoke stops after the isolation check
  - [ ] Other:

- [ ] **A59. Is CRM_PUBLIC_URL set in hosted mode (alongside CRM_BASE_DOMAIN) refused or ignored?** — built (task foundation/09 · server/internal/config/config.go (checkMode); docs/SPEC.md §4.6 configuration table)
  The decision says CRM_PUBLIC_URL is required with CRM_SINGLE_WORKSPACE but not what happens when it is set in hosted mode. Refusing makes a misconfiguration show up at start. deploy/.env.example leaves it empty, and empty counts as unset.
  - [x] Refused at start: a configuration error naming CRM_PUBLIC_URL _(recommended, built)_
  - [ ] Ignored: hosted links use the workspace's subdomain regardless
  - [ ] Other:

- [ ] **A60. When both CRM_BASE_DOMAIN and CRM_SINGLE_WORKSPACE are set, which variable does the error name?** — built (task foundation/09 · server/internal/config/config.go (checkMode))
  Error wording only. Either one points the operator to the conflict.
  - [x] CRM_SINGLE_WORKSPACE ("cannot be set together with CRM_BASE_DOMAIN") _(recommended, built)_
  - [ ] CRM_BASE_DOMAIN
  - [ ] Other:

- [ ] **A61. Does the first ready probe after start log 'ready again'?** — built (task foundation/10 · server/internal/app/app.go (readinessState))
  The spec says info once when all are ready 'again', which suggests logging only after a period of not-ready.
  - [x] No: the server starts as ready, so only a change from not-ready logs info _(recommended, built)_
  - [ ] Yes: log the first ready probe as info
  - [ ] Other:

- [ ] **A62. If a different dependency fails while one is already failing, does that log a new warning?** — built (task foundation/10 · server/internal/app/app.go (readyz, readinessState.set))
  /readyz stops at the first failing check, so the dependency named in the 503 can change while the server stays not ready; a new warning keeps the log matching the 503.
  - [x] Yes: a change in which dependency is failing logs a new warning naming it _(recommended, built)_
  - [ ] No: warn only on the change from ready to not-ready
  - [ ] Other:

## Settled

- A1. Which configuration variables are required at start? → Other: "DB password at least. We should also allow email to be piped to stdout/logs if we don't have it configured." (Wille, 2026-12-14) CRM_DATABASE_URL is required; CRM_SMTP_URL is optional: without it, outgoing emails are written to stdout instead of sent, with a warning at start that email is not configured. CRM_SESSION_KEY stays required (sessions can't be signed without it). (changed from what was built) (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-configuration-database-required-one-of-base-domain-or-single.md (task foundation/01) (answer task foundation/08)
- A2. Is CRM_BASE_DOMAIN required in single-workspace (self-hosting) mode too? → No: exactly one of CRM_BASE_DOMAIN or CRM_SINGLE_WORKSPACE (Wille, 2026-12-14: "no"). In single-workspace mode, links in emails take their origin from a public-URL setting (e.g. `CRM_PUBLIC_URL`), required in that mode; and emails written to stdout without SMTP go to plain stdout, never through the structured logs or OTLP, since they carry invite and reset tokens (both agreed: "ok on all") (changed from what was built) (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-configuration-database-required-one-of-base-domain-or-single.md (task foundation/01) (answer task foundation/09)
- A3. What form does CRM_SESSION_KEY take? → At least 32 random bytes, base64-encoded (standard or URL alphabet, padded or not), e.g. `openssl rand -base64 32` (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-session-key-at-least-32-random-bytes-base64.md (task foundation/01)
- A4. Do requests get trace ids when no OTLP endpoint is configured? → Yes: the SDK tracer provider runs without an exporter, so logs, the Traceparent header and error bodies always carry a trace id; nothing is exported (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-logs-only-for-exceptional-events-trace-ids-without-a-collect.md (task foundation/01)
- A5. How long is the graceful shutdown grace? → 8 s fixed (DefaultShutdownTimeout), under Docker's default 10 s before SIGKILL (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-graceful-shutdown-waits-8-seconds.md (task foundation/01)
- A6. Should the server write an access log line per request? → No: traces and otelhttp metrics cover requests, keeping logs quiet and free of client IPs and paths (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-logs-only-for-exceptional-events-trace-ids-without-a-collect.md (task foundation/01)
- A7. At what level is a failing readiness check logged? → Other: warn once when readiness changes to not-ready (naming the dependency) and info once when it is ready again; nothing on repeated probes (Wille asked for a recommendation, 2026-12-14; logs only for exceptional events: "logs should be quiet, only for exceptional events. Tracing is for request level stuff.") (changed from what was built) (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-logs-only-for-exceptional-events-trace-ids-without-a-collect.md (task foundation/01) (answer task foundation/10)
- A39. Where do links point in single-workspace mode when CRM_PUBLIC_URL is unset? → https://<CRM_BASE_DOMAIN>, until task foundation/09 makes CRM_PUBLIC_URL required in that mode; crmd admin create-workspace refuses without an origin (Wille Faler, 2026-12-14) → docs/decisions/2026-12-14-configuration-database-required-one-of-base-domain-or-single.md (task foundation/05)
