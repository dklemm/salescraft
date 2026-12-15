---
title: Base components
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/base/, web/package.json, web/package-lock.json, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/01] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/base/Button.test.tsx, web/src/ui/base/FormField.test.tsx, web/src/ui/base/Select.test.tsx, web/src/ui/base/Avatar.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T00:30:04.920Z'
base: 997aabda48e6bb3cd973891d8a4bece4193cf3b5
built: '2026-12-15T00:40:22.954Z'
built-tree: 74e0a0a1605e193bd009446a05ad70bf07ada20b
units: [dependencies, web-i18n, web-ui]
blocked-by:
---

## Brief

Step 3 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 1 day:

Base components: Button, IconButton, TextInput, PasswordInput, Textarea, Select, Checkbox, RadioGroup, Switch, FormField, Badge, Avatar, Kbd, Spinner, Card, Icon (lucide-react); `ui` catalogue namespace in 12 locales

The design is in docs/proposals/design-system.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/design-system.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/design-system.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/design-system.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/ui/base/Button.test.tsx`
- `web/src/ui/base/FormField.test.tsx`
- `web/src/ui/base/Select.test.tsx`
- `web/src/ui/base/Avatar.test.tsx`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
- Built in `web/src/ui/base/` (barrel `index.ts`): Button, IconButton, TextInput, PasswordInput, Textarea,
  Select, Checkbox, RadioGroup, Switch, FormField (+ `useFieldControl`), Badge, Avatar (+ `initials`),
  Kbd, Spinner (+ `SpinnerGlyph`), Card, Icon (lucide re-exports). Dependencies pinned: @radix-ui/react-select
  2.4.4, react-checkbox 1.4.4, react-radio-group 1.5.4, react-switch 1.4.4 (MIT), lucide-react 1.91.0 (ISC).
- Assumption: the components' own texts are under `ui.*` in the `common` namespace, not a `ui` namespace:
  adding a namespace needs `web/src/i18n/index.ts` (NAMESPACES), which no task owns.
- Decision: docs/decisions/2026-12-15-formfield-wires-its-control-through-react-context.md.
- Conventions: a loading Button stays focusable (`aria-disabled`, `aria-busy`, clicks and submits
  suppressed) rather than `disabled`; PasswordInput's toggle keeps the name "Show password" with
  `aria-pressed`; Avatar is `role="img"` named by the name unless `decorative`; Select option values are
  non-empty ("" shows the placeholder); `ui/theme/tokens.test.ts` fails on any `var(--…)` in a component stylesheet
  not declared in tokens.css (moved there from per-folder `styles.test.ts` files).
