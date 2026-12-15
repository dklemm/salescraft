---
title: 'Contacts and timeline texts live in the shell and common catalogues'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web]                  # one or two of the spec's areas, e.g. invoicing
spec: [R-5.2.2]              # the docs/SPEC.md section(s)
tests: [web/src/i18n/catalogues.test.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/10
---

## Trigger

Task crm-core/10 adds the people and organisations screens and the timeline. Its paths cover the
locale catalogues but not `web/src/i18n/index.ts`, which lists the namespaces the app loads and the
catalogue tests check.

## Decision

The screens' texts are the `contacts` block of the `shell` namespace; the timeline and composer, which
deal pages will use too, are the `timeline` block of `common`. This follows task crm-core/09, which put
the settings texts in `shell`.

## Alternatives turned down

- New `contacts` and `timeline` namespaces: cleaner splitting and lazy loading, but they need
  `web/src/i18n/index.ts` changed, outside this task. Worth doing when a task owns the i18n setup; the
  keys can move then without changing any text.
