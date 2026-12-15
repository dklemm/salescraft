---
title: 'Web routes: path parameters in the small router, feature routes gathered from features/*/routes.tsx'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web]                  # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.7, R-5.1.2]     # the docs/SPEC.md section(s)
tests: [web/src/app/router.test.tsx, web/src/features/shell/Shell.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/09
---

## Trigger

Task crm-core/09 needs path parameters (`/deals/:id`, `/people/:id`) and the navigation for Deals, People,
Organisations and Settings. The screens behind them come in crm-core/10 to /12, whose builders own
`web/src/features/<feature>/` but not `web/src/app/`, so they could not add a route to a central table.

## Decision

- The small router from the web tooling decision (2026-12-14) stays and gains path parameters: `matchPath`
  matches segment by segment, decodes `:name` segments, ignores a trailing slash and answers no match for
  bad encoding; `resolve` picks the most specific route (a literal segment beats a parameter); `pathOf`
  builds a path with each parameter encoded. `useSearchParams` keeps a page's state in the query string,
  replacing the history entry by default.
- The app's own routes are `/` and `/members` (`web/src/app/routes.tsx`). Every feature with pages
  exports `routes: RouteDef[]` from `web/src/features/<feature>/routes.tsx`; the app gathers them with
  Vite's `import.meta.glob(..., { eager: true })`, sorted by file, so the order is stable.
- The navigation (`web/src/features/shell/nav.ts`) lists every planned page; an entry shows only once a
  route serves its path (`hasRoute`), so later screens appear in the sidebar and palette by adding their
  `routes.tsx`. An entry may name the roles that see it (Settings: owners and admins).

## Alternatives turned down

- **TanStack Router (or React Router):** typed routes and loaders, but a dependency and a migration of the
  whole app for what is still a handful of pages; the small router is about 150 lines and fully tested.
  Revisit when nested layouts or route loaders are needed.
- **A central route table in `web/src/app/`:** simplest, but each screen task would have to edit a file
  it does not own, and parallel tasks would collide on it.
- **Showing every nav entry from the start:** links to pages that do not exist yet would lead to "Page
  not found".

## Conventions taken during the build

- A route's page receives `{ me, params }`; settings pages wrap themselves in the settings layout in their
  own `routes.tsx`.
