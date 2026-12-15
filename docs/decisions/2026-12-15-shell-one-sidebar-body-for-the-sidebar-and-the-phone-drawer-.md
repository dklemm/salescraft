---
title: 'Shell: one sidebar body for the sidebar and the phone drawer, account actions shared by menu and palette'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [ux]                   # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-5.1.2, docs/SPEC.md R-5.1.5]                   # the docs/SPEC.md section(s)
tests: [web/src/features/shell/Shell.test.tsx, web/src/app/App.test.tsx]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/08       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building the shell of docs/proposals/design-system.md §3.3 (task design-system/08): a left sidebar that
becomes a drawer below 48 rem, and palette commands that do what the user menu does (change the
language, sign out).

## Decision

- The sidebar's contents (line switcher, search button, navigation, user menu) are one component,
  `SidebarBody` in `web/src/features/shell/Shell.tsx`, rendered in the `<aside>` and, at phone width,
  inside the design system's `Drawer` (side left) opened from a slim top bar. Which one shows is CSS
  alone (`Shell.module.css`, `@media (max-width: 48rem)`); no JavaScript reads the viewport. The drawer
  mounts its copy only while open, so a page never holds two live copies.
- The account actions (change language, sign out) live in one `AccountProvider`
  (`web/src/features/shell/account.tsx`) holding the two mutations; the user menu and the palette's
  commands both call it, and its failures are shown in one place above the page
  (`AccountFailure`), whichever started them.
- The navigation is the list `web/src/features/shell/nav.ts` (path, label key, icon, `g` letter); the
  sidebar links and the palette's "Go to" commands with their shortcuts are both built from it.

## Alternatives turned down

- A `matchMedia` hook choosing between sidebar and drawer: more code, a flash on first render, and
  jsdom has no layout to test it against; CSS does the same with nothing to keep in step.
- Each of menu and palette with its own mutations: two places to show a failure, and a failure from the
  palette would have had nowhere visible to go once the palette closed.
- Separate nav definitions for the sidebar and the palette: they would drift as later proposals add pages.

## Conventions taken during the build

- The shell's icons (house, users, search, menu) are drawn in `web/src/features/shell/glyphs.tsx` in
  lucide's grid, as `ui/overlay/CloseGlyph.tsx` did, because `ui/base/Icon.tsx` (the one place lucide is
  imported) does not export them and lies outside this task; they move to `Icon` when it does.
