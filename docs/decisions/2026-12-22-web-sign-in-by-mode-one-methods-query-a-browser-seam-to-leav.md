---
title: 'Web sign-in by mode: one methods query, a browser seam to leave for the provider, the callback''s outcome read once from the address'
date: 2026-12-22
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth, web]            # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-5.1.1, docs/SPEC.md R-5.1.28]
tests: [web/src/features/auth/Login.test.tsx, web/src/features/auth/AuthScreens.test.tsx, web/src/features/settings/SignIn.test.tsx, web/src/features/shell/Shell.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: auth/05                # where it came from: docs/proposals/auth.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task auth/05 builds the web side of sign-in with a provider: five places (the sign-in page, the
accept-invite page, Settings › Sign-in, the members page and the user menu) need to know how the
workspace signs in, and three of them send the browser to the provider and back.

## Decision

- One query, `useSignInMethods` in `web/src/features/auth/api.ts`, reads `GET /v1/auth/methods` for
  every page (key `auth-methods`, a minute fresh). A refused start, a `password_signin_disabled` sign-in
  and a mode switch read it again, so a page follows a switch made meanwhile.
- The pages before sign-in show "Loading…" until the methods are read, then one form; when they cannot
  be read the password form shows (the server refuses it in `oidc` mode and the page reads the methods
  again), so a page never swaps one form for another under the reader.
- Leaving for the provider goes through `browser.open(url)` (an object in `features/auth/api.ts`), which
  tests replace with `vi.spyOn`; the start's mutation never settles, so its button stays busy while the
  browser leaves.
- The callback's `?error=` and `?linked=1` are read once (`useOutcome` in `features/auth/outcome.ts`)
  and then dropped from the address bar, as the link token is from the fragment.
- Texts: the callback's messages in the `auth` catalogue (`callback.*`), Settings › Sign-in in `shell`
  (`settings.signIn.*`, as every settings page), removing and blocking in `members`; no new namespace.

## Alternatives turned down

- A `go` prop as the consent page has (`features/connect`): the user menu and Settings › Sign-in sit
  deep in the shell and the settings page, so the prop would run through components that do not use it.
- Each page fetching the methods itself: five copies of one read, and no single place to refetch after
  a switch.
- Reading the outcome through the router's query string: the address is cleaned with `replaceState`,
  which the router does not see, and the outcome must show once, not on every render.
- Showing the password form while the methods load: in `oidc` mode it would flash and then turn into
  the provider's button, changing the page under the reader.
- A `signIn` catalogue namespace: the list of namespaces (`web/src/i18n/index.ts`) is outside the task,
  and the settings pages keep their texts in `shell` already
  (docs/decisions/2026-12-15-contacts-and-timeline-texts-live-in-the-shell-and-common-cat.md).

## Conventions taken during the build

- The helpers of the provider form are `features/settings/signInForm.ts` (not `signIn.ts`, which
  differs from `SignIn.tsx` only in case and breaks on case-insensitive file systems).
