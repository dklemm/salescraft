---
title: 'Line colours reach the CSS through a data-colour attribute, one rule per colour'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web]                  # one or two of the spec's areas, e.g. invoicing
spec: ['§5.1 UX (web)']      # the docs/SPEC.md section(s)
tests: [web/src/ui/base/LineBadge.test.tsx, web/src/ui/theme/tokens.test.ts, web/src/ui/theme/contrast.test.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/13            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/13: each business line shows its colour (one of twelve, R-3.2.1) as a dot beside its
name, in the line switcher, settings and record screens (R-5.1.12). The component has to pick the
colour's tokens at run time from the line's data.

## Decision

Each colour has three named tokens in `tokens.css` (`--line-<colour>`, `-subtle`, `-text`), with the
list of colours in `web/src/ui/theme/lineColours.ts`. `LineBadge` (ui/base) sets `data-colour` on its
element, and `LineBadge.module.css` has one rule per colour reading that colour's tokens
(`.line[data-colour='teal'] .dot`, `.badge[data-colour='teal']`). A test checks every colour of the list
has its rules, and tokens.test.ts that the tokens exist and nothing else is declared under `--line-`.

## Alternatives turned down

- An inline `style` setting a local custom property (`--line-solid: var(--line-teal)`): style attributes
  sit badly with the page's CSP (no `unsafe-inline` for styles, R-4.2.3), and the stylesheets may read
  only tokens `tokens.css` declares (R-5.1.6), so a local property would need a placeholder token.
- One generated class per colour looked up from the CSS Module (`styles[colour]`): works, but the
  attribute keeps the colour visible in the DOM for tests and devtools, and the class names would collide
  with the variant names.
- Colours in TypeScript (hex values in a map): refused by the rule that `tokens.css` is the one source of
  colour values (tokens.test.ts) and would bypass the light-dark() switch.
