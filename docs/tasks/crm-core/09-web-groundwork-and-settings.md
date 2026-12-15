---
title: Web groundwork and settings
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/app/, web/src/features/shell/, web/src/features/settings/, web/src/features/records/, web/src/api/, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/08, design-system/10] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [R-5.1.2, R-5.1.5, R-5.1.7, R-5.1.8, R-5.1.9, R-5.2.3] # the docs/SPEC.md section(s)
acceptance: [web/src/app/router.test.tsx, web/src/features/records/money.property.test.ts, web/src/features/records/CustomFieldInput.test.tsx, web/src/features/settings/Pipelines.test.tsx, web/src/features/settings/BusinessLines.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T05:55:17.336Z'
base: 3cd1a09c0b9a51c4448149ccced99138fc5ec5ce
built: '2026-12-15T06:29:32.899Z'
built-tree: 9b639e44aac537bfb8b6261fed4b5d72cf7ede7b
units: [web, web-crm, web-i18n]
blocked-by:
---

## Brief

Step 9 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1–1.5 days:

Web groundwork and settings: path parameters in the router; navigation (Today, Deals, People, Organisations, Settings); line colours in the switcher; shared record pieces (money input and format, custom field inputs and display, owner and record pickers); settings screens (lines with template, pipelines and stage editor, products, custom fields, activity types, lost reasons)

The design is in docs/proposals/crm-core.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/crm-core.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/crm-core.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/crm-core.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/app/router.test.tsx`
- `web/src/features/records/money.property.test.ts`
- `web/src/features/records/CustomFieldInput.test.tsx`
- `web/src/features/settings/Pipelines.test.tsx`
- `web/src/features/settings/BusinessLines.test.tsx`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Router: path parameters, most specific route wins, query-string state (`useSearchParams`); feature
  routes are gathered from `web/src/features/*/routes.tsx` (decision 2026-12-15 "Web routes: path
  parameters in the small router, feature routes gathered from features/*/routes.tsx"). Nav entries show
  once their route exists, so Deals, People and Organisations appear with crm-core/10–11; Today replaces
  Home's label with crm-core/12.
- Commands from the web: `web/src/api/catalogue.ts` (`useCommand`, `sendCommand`, typed by the
  generated schema; `If-Match` from the version read; the catalogue queries invalidated on settle).
- Shared record pieces in `web/src/features/records/`: `money.ts` (format and parse, property-tested in
  all 12 locales), `MoneyInput`, `CustomFieldInput`, `CustomFieldValue`/`customFieldItems`, `OwnerPicker`,
  `RecordPicker` (search debounced 150 ms).
- Settings in `web/src/features/settings/`, one route per section (R-5.1.8).
- Texts: the settings' texts are in the `shell` namespace (`settings.*`) and the record pieces' in
  `common` (`records.*`), because a new namespace needs `web/src/i18n/index.ts`, outside this task.
- Not built here: line colours as swatches in the switcher. `web/src/ui/theme/tokens.css` has no
  line-colour tokens and no stylesheet outside it may hold a colour literal (R-5.1.6); the colours are
  named in words in settings until design-system adds 12 line-colour tokens with contrast checks.
- Assumptions, marked in docs/SPEC.md R-5.1.2, R-5.1.7 to R-5.1.9 and R-5.2.3 and reported to the workflow: the line
  dialog starts on the generic template; dates are typed as YYYY-MM-DD in a text field; members see a
  "for owners and admins" page in settings; archived pipelines, products and activity types are not
  listed (no restore, crm-core#a24); archive and restore of a line send `If-Match`; lead fields wait for
  the leads screens; keys are made from labels; `.` is a decimal point where the locale does not group
  with it; negative amounts only in custom money fields; an owner who lost access stays shown; settings
  sections are separate routes.
