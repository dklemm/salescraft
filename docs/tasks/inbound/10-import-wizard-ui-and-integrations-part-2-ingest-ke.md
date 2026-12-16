---
title: 'Import wizard UI and Integrations part 2 (ingest keys, PQL rule editor), signals in the lead drawer, 12 locale'
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/import/, web/src/features/integrations/, web/src/features/leads/, web/src/app/, web/src/api/, web/src/i18n/locales/, web/e2e/, docs/SPEC.md, web/src/features/shell/, web/src/i18n/, scripts/stack.sh, deploy/.env.example, deploy/README.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/05, inbound/08, inbound/09] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [R-5.1.18, R-5.1.19, R-5.1.20] # the docs/SPEC.md section(s)
acceptance: [web/src/features/import/ImportWizard.test.tsx, web/src/features/integrations/IngestKeys.test.tsx, web/src/features/integrations/PqlRules.test.tsx, web/e2e/import.spec.ts, web/e2e/ingest.spec.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T00:13:39.159Z'
base: ca978a1f853531c018cf0641ef44447462b69036
built: '2026-12-16T01:02:10.207Z'
built-tree: 5156ff89bab41bca04731b197927c5c243483c8e
units: [infra, web-e2e, web-i18n, web-inbound]
blocked-by:
---

## Brief

Step 10 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1.5 days:

Import wizard UI and Integrations part 2 (ingest keys, PQL rule editor), signals in the lead drawer, 12 locales, Playwright journeys

The design is in docs/proposals/inbound.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/inbound.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/inbound.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/inbound.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/features/import/ImportWizard.test.tsx`
- `web/src/features/integrations/IngestKeys.test.tsx`
- `web/src/features/integrations/PqlRules.test.tsx`
- `web/e2e/import.spec.ts`
- `web/e2e/ingest.spec.ts`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Import wizard (`web/src/features/import/`, R-5.1.20): `/import` and `/import/<id>`, with four steps
  (File, Columns, Dry run, Result). The file is chosen through a transient file input, as decision
  2026-12-16 "The import picks its file through a transient file input…" records.
- Settings › Integrations part 2 (R-5.1.19): a products picker (`?product=`), ingest keys (shown once,
  with shell and Node signing examples) and a PQL rule editor with a live preview. The shown-once
  dialog and the revoke confirmation are now shared with capture tokens (`ShownOnce.tsx`).
- Lead drawer (R-5.1.18): the names of the matched rules and "Product activity" (signals). The Leads
  header gets an "Import a CSV" link; its link and the empty inbox's link open `/import?kind=leads&line=`.
- A new `import` namespace, plus new integrations and leads texts, in all 12 locales.
- Tests:
  - `ImportWizard.test.tsx`, `import/api.property.test.ts`, `IngestKeys.test.tsx`, `PqlRules.test.tsx`
    and `pql.property.test.ts`.
  - Two new tests in `Leads.test.tsx`. The empty-inbox test now expects the import link, because the
    page exists (R-5.1.18, #a59).
  - The journeys `web/e2e/import.spec.ts` and `web/e2e/ingest.spec.ts`, and Import and
    Settings › Integrations added to the axe sweep in `web/e2e/a11y.spec.ts`, in light and dark.
- Acceptance paths now point at `web/e2e/…`, where the suite lives, as in inbound/05.
- Needs a change outside this task: `scripts/stack.sh` `stack_secrets_env` has to set `CRM_INGEST_KEY`
  (`openssl rand -base64 32`). Without it, the stack runs with ingest off and `web/e2e/ingest.spec.ts`
  fails with 409 `ingest_not_configured`. With the key exported, the journey passes.
- Assumptions made (spec markers #a120 to #a130 in docs/assumptions/inbound.md): the products picker,
  the signing examples with the secret written in, the 5 MB check in the page, no tags for every row
  and no list of earlier imports, error rows for the first 200 rows only, where Import is reached,
  targets already used being disabled, a new rule starting with "Signed up", the checks in the rule
  dialog, signals only for product leads, and ingest keys not being renamed.
