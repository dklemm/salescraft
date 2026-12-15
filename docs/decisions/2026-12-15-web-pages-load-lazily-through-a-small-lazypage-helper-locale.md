---
title: Web pages load lazily through a small lazyPage helper; locale catalogues and page-only libraries in chunks of their own
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web]                  # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.7]              # the docs/SPEC.md section(s)
tests: [web/src/app/bundle.test.ts, web/src/app/lazy.test.tsx, web/src/app/App.lazy.test.tsx, web/src/ui/ErrorBoundary.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/13       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

`vite build` (the gate's build-web) warned "Some chunks are larger than 500 kB": the app's one entry
chunk was 703 kB minified. Task design-system/13 asked for the web bundle to be split by route, the
shell, sign-in and i18n setup kept in the entry, and `chunkSizeWarningLimit` left alone.

## Decision

- Every page of the signed-in app is a `lazyPage(() => import('./X').then((m) => m.X))` in its
  feature's `routes.tsx` (members' in `app/routes.tsx`). `app/lazy.tsx` keeps one cache per page, like
  React.lazy's, read with React 19's `use`; App wraps the page in `<Suspense fallback={<PageLoading />}>`
  inside the page's error boundary, so the shell stays while a page loads. The settled promise carries
  `status: 'fulfilled'` so a page already loaded renders without suspending.
- A chunk that fails to load throws `networkError()` (an `ApiError` with code `network`, status 0); the
  error boundary shows an `ApiError` with `ErrorMessage` (as a failed request is shown) and reports it
  only when `unseenByServer` (as `api/queries.ts` does). The failure is kept for the router's current
  `visit` (a counter the router now keeps for each navigation), so React's own retry of a failed render
  does not download again in a loop; the next navigation tries again. App keys the page's boundary on
  the path and resets it on every `visit`, so the page's own link (the same path) tries again too.
- A page shown inside another lazy page (a settings section inside the settings page) is started with
  `preload()` from the route, so both chunks download at once, and the outer page has a Suspense of its
  own around the inner one, so its header and section list stay while a section loads.
- `vite.config.ts` code-splitting groups: one `messages-<locale>` chunk per locale (the 12 catalogues,
  572 kB of JSON, were most of the entry), then `react`, then `dnd` (@dnd-kit, the deals board only) and
  `markdown` (react-markdown and its parser, the timeline only) before `i18n`, `ui` and `vendor`. Order
  matters: a group takes in the dependencies of its modules that no earlier group took, so `dnd` ahead
  of `react` swallowed React and made the entry load drag and drop.
- `app/bundle.test.ts` builds the app (written to a temporary directory: Vite reports chunk sizes only
  when it writes) and fails on any chunk over 500 kB, on any build warning, on a page module or
  @dnd-kit / react-markdown loaded with the entry, and on the shell, sign-in or i18n setup not in it.
  Which modules are pages is read from the build's module graph, not listed: every `routes.tsx` may
  import modules of `src/features/` only dynamically, and none of those may load with the entry.

## Alternatives turned down

- React.lazy directly: it caches a rejected import for good, so a page whose chunk failed once (a lost
  connection) could never load again without a full reload.
- Raising `chunkSizeWarningLimit`: the task forbids it, and it hides the cost rather than removing it.
- Loading only the active locale's catalogue (dynamic import per locale in `src/i18n`): the biggest
  saving at start, but `src/i18n/` is outside the task's paths and i18next would initialise
  asynchronously; left for a later task. The per-locale chunks are already shaped for it.
- One `messages` chunk for all catalogues: 520 kB, itself over the limit.
- A build-output script in the Makefile instead of a Vitest test: the test runs in `make test`, needs no
  earlier build, and fails with the chunk named.
- Lazy-loading the command palette (cmdk): it is the shell's, on every page; splitting it would only add
  a round trip on first open.

## Conventions taken during the build

- `preloadPages()` (app/lazy.tsx) loads every page's chunk; App.test and router.test call it in
  `beforeAll`, since React warns of a page suspending inside a test's user event.
- A preload counts as visit -1, so a failed preload is tried again when its page is shown.
