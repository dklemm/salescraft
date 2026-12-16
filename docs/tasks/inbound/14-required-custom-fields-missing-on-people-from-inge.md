---
title: Required custom fields missing on people from ingest or capture; GET /v1/activities lead filter
proposal: docs/proposals/inbound.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [web/src/features/contacts/, web/src/i18n/locales/, web/src/i18n/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/13]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/features/contacts/PersonDetail.test.tsx, server/internal/app/commands_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Left from inbound/13, which did not own these paths.
- People created by ingest or `capture.submit` are created without the workspace's required person
  custom fields (inbound/13's assumption). The person page and the people list show such a field as
  missing (a clear "Missing" next to the field, and the edit form asks for it), so members can fill it
  in. 12 locales, written natively. Unit tests for both views.
- GET /v1/activities takes a `lead` filter (the reader's `Filter.Lead` exists and the timeline uses
  it; only the REST adapter in server/internal/app/commands.go lacks it), with the usual line access.
  Regenerate the contract (`make gen`) and test it against the real database.

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
