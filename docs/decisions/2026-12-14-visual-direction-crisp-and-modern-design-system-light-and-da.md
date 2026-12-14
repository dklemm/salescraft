---
title: 'Visual direction: crisp and modern design system, light and dark'
date: 2026-12-14
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [ux]                   # one or two of the spec's areas, e.g. invoicing
spec: ['§5.1 UX (web)']                     # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Wille on 2026-12-14, after the foundation's screens: "the look-and-feel is a bit uninspiring. Can we make
it more attractive?" Offered three directions, he chose "Crisp & modern".

## Decision

The web app gets a design system in the crisp, modern direction of tools like Linear and Attio: neutral
greys with one confident accent colour, a tight sans-serif type scale, subtle borders and shadows, dense
but airy tables, a polished kanban board, and light and dark themes. It is built as tokens and shared
components that every screen uses, applied to the existing screens first (proposal `design-system`).

## Alternatives turned down

- Warm and friendly (Pipedrive/HubSpot: rounded cards, softer colours, illustrations): not chosen.
- Bold and branded (strong brand colour, distinctive display font): not chosen; also premature while the
  product name is open.
