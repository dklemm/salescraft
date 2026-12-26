---
title: 'Web: sign-in page by mode, Settings → Sign-in, blocked members'
proposal: docs/proposals/auth.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/auth/, web/src/features/settings/, web/src/features/members/, web/src/features/shell/, web/src/i18n/locales/, web/src/features/agents/Agents.test.tsx, web/src/ui/messages.module.css] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/04, auth/07] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §5.1, docs/SPEC.md §4.5] # the docs/SPEC.md section(s)
acceptance: [web/src/features/auth/Login.test.tsx, web/src/features/settings/SignIn.test.tsx, web/src/features/members/Members.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-22T17:09:56.218Z'
base: 2f62688d1b7d9fb2f69fd1d48052cea3790e9a48
built: '2026-12-22T18:13:23.258Z'
built-tree: 25e5f1ca864ad87ef7bde7c3bc7e5ea1f4f5b7ac
units: [web, web-agents, web-crm, web-i18n]
blocked-by:
---

## Brief

Build step 5 of docs/proposals/auth.md (§3.4), with the generated client only (no business logic in
the web app).

- **Sign-in page** (`web/src/features/auth/Login.tsx`): reads `GET /v1/auth/methods`; `oidc` mode shows
  only "Sign in with <name>" (start → navigate to `url`); `password` mode today's form. `?error=`
  codes from the callback show their message. Accept-invite in `oidc` mode sends the person to sign in.
- **Settings → Sign-in** (`web/src/features/settings/`, owners and admins): the provider form
  (display name, issuer, client ID, client secret write-only with "stored" / "enter again"), the
  redirect URI with a copy button, "Check" (save, then the `link` flow, back to this page), allowed
  domains with a warning when empty, newcomer line access (the members' AccessPicker), and for owners
  the mode switch, whose dialog states the outcome before OK (§5.1: nothing changes until OK).
- **Members page:** blocked people with "let back in"; in `oidc` mode the remove dialog says the person
  will be blocked.
- **Account:** a "link <name>" action in `password` mode when a provider is set.
- **Found while building auth/02:** a member may now have no lines (an empty chosen set, decision Q1):
  the AccessPicker, the invite dialog and the member drawer show and allow it. The callback redirects
  to `/login?error=<code>` and, after a `link`, to `/settings/sign-in?linked=1` or `?error=<code>`:
  both pages read these and show the outcome in the person's language.
- **From auth/07:** the accept-invite page in oidc mode offers "Accept with <name>" when the link carries
  a token (start with purpose `accept_invite` and the token from the fragment), and the sign-in page
  shows `?error=oidc_invite_link_needed` as "Open the link in your invite email to join <workspace>".
- Every new text in the 12 locales, written for each market (`.agents/review-context.md`
  "localisation"; de-CH uses "ss").

Rests on docs/proposals/auth.md (accepted 2026-12-22 with its recommendations) and
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md.
Update docs/SPEC.md for what this task builds (the sections in `spec:`), marking every choice the spec
and the proposal leave open as an assumption (`discipline assumptions add`). docs/ is not in `owns`
(as for managed-postgres/01: `main`'s work file owns it); this branch lives in the fork, so change it
anyway and say so under "Built".

Done: the tests below pass, and the gate.

## Tests

- `web/src/features/auth/Login.test.tsx`: both modes, each error code.
- `web/src/features/settings/SignIn.test.tsx`: the form, secret states, empty-domains warning, owner-only
  switch, the dialog's outcome text, errors from the server shown.
- `web/src/features/members/Members.test.tsx`: blocked list, let back in, the remove dialog in `oidc`
  mode.
- Catalogue tests cover the new keys in every locale.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- docs/ changed although it is not in `owns` (as the brief says: this branch lives in the fork):
  docs/SPEC.md R-5.1.1, R-5.1.2, R-5.1.3, R-5.1.8, the new R-5.1.28 and a pointer in R-4.5.28; decision
  docs/decisions/2026-12-22-web-sign-in-by-mode-one-methods-query-a-browser-seam-to-leav.md.
- Conventions: one methods query for every page (`features/auth/api.ts`), `browser.open` as the seam
  for leaving to the provider, `?error=`/`?linked=1` read once and dropped (`features/auth/outcome.ts`);
  texts in `auth` (`callback.*`), `shell` (`settings.signIn.*`, `userMenu.link`), `members`
  (`remove.*`, `blocked.*`) and `common` (`access.noLines`).
- Assumptions (the spec marks them docs/assumptions/auth.md#a39 to #a50): the password form while the
  methods cannot be read (a39); the workspace named by its address in "join <workspace>" (a40); the
  accept-invite page without a token in oidc mode sends to /login (a41); "Remove from workspace" in the
  row menu, not on one's own row, a reason only in oidc mode (a42); the blocked list in oidc mode, and
  in password mode while anyone is blocked (a43); Sign-in last among the settings sections (a44);
  "Save and check" saves what changed, then links (a45); the domains in one comma-separated field, the
  warning while it is empty (a46); no "remove provider" or "clear the secret" yet (a47); a member's link
  outcome shown on /settings/sign-in above "Settings are for owners and admins" (a48); the
  switch-back confirmation's text (a49); an empty chosen set sent as such from the access picker, which
  offers it also with no lines, without a hint that would appear and vanish as boxes are ticked (a50).
- Outside the task's paths: `web/src/features/agents/Agents.test.tsx` ("lists every settings section")
  pins the section list and needs `'/settings/sign-in'` added after `'/settings/outreach'`.
