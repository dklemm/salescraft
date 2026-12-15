---
title: Deal texts live in a deals catalogue namespace
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web]                  # one or two of the spec's areas, e.g. invoicing
spec: [R-5.2.2, R-5.1.13, R-5.1.14]
tests: [web/src/i18n/catalogues.test.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/11
---

## Trigger

Task crm-core/11 adds the deals board, list and page, about 150 messages. Unlike crm-core/10, its paths
include `web/src/i18n/`, so it can add a namespace (see
docs/decisions/2026-12-15-contacts-and-timeline-texts-live-in-the-shell-and-common-cat.md, which named
a namespace of its own as the cleaner choice once a task owns the i18n setup).

## Decision

The deal screens' texts are a `deals` namespace (`web/src/i18n/locales/<locale>/deals.json`), listed
in `NAMESPACES` in `web/src/i18n/index.ts`, so the catalogue tests check it like the others. Words the
deal screens share with other records stay where they already are: role names and fee types in
`common:timeline.values`, the timeline and composer in `common:timeline`.

## Alternatives turned down

- A `deals` block in `shell`, as crm-core/09 and /10 did for settings and contacts: `shell` would grow
  past 600 messages per locale, and a later split would move keys every locale's translator has to
  check again.
- Moving the contacts and settings blocks out of `shell` in the same change: outside this task's
  screens; it changes no text and can be done by a task that owns them.

## Conventions taken during the build

- The deal page's layout classes (`page`, `panel`, `list`, `link`, ...) are composed from
  `web/src/features/contacts/Contacts.module.css` (`composes:`) rather than copied, so the record
  pages share one layout and the duplication check stays quiet.
