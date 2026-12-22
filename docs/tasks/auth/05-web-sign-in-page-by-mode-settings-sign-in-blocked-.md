---
title: 'Web: sign-in page by mode, Settings → Sign-in, blocked members'
proposal: docs/proposals/auth.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/auth/, web/src/features/settings/, web/src/features/members/, web/src/features/shell/, web/src/i18n/locales/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/04, auth/07]        # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §5.1, docs/SPEC.md §4.5] # the docs/SPEC.md section(s)
acceptance: [web/src/features/auth/Login.test.tsx, web/src/features/settings/SignIn.test.tsx, web/src/features/members/Members.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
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
