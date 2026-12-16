---
title: 'The browser tests ignore WebKit''s unused-preload hint for the app''s own chunks'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [design-system]                     # one or two of the spec's areas, e.g. invoicing
spec: []                     # the docs/SPEC.md section(s)
tests: [web/e2e/harness.spec.ts]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The full gate failed once in WebKit on web/e2e/leads.spec.ts (2026-12-16, during reports/02's
verification) with a console warning the guard (web/e2e/guard.ts) fails every test on: "The resource
http://crm.e2e.test:8080/assets/markdown-….js was preloaded using link preload but not used within a
few seconds from the window's load event." Nothing else went wrong: the journey's steps had passed.

## Decision

The guard lets through, in WebKit's exact words, its unused-preload hint for a script under the app's
own /assets/ (a page chunk or a chunk Vite preloads with it); every other warning, and the same hint for
another origin or a non-script resource, still fails the test. Root cause: when a lazy page loads, Vite
inserts modulepreload links for the chunks that page imports (the markdown renderer for the lead
drawer's timeline). WebKit counts a preload as unused when the module has not run a few seconds after
the load event; on a loaded machine (the gate runs three browsers at once) the page chunk can take that
long, so the hint depends on timing, not on the app. The chunk is loaded and run all the same.

## Alternatives turned down

- Turn off Vite's module preloading (build.modulePreload): slower page loads for every user, to quiet a
  hint only WebKit gives under load.
- Load the markdown renderer lazily inside the timeline: moves the same preload to another chunk, and
  adds a loading state to every timeline.
- Retry the test: re-running until green is not a fix (CLAUDE.md).
