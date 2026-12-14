---
title: 'Change: At what level is a failing readiness check logged → Other: warn once when readiness changes to not-ready (naming'
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/app/] # the paths this task changes; nobody else edits them meanwhile
depends-on: []               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [Health]               # the docs/SPEC.md section(s)
acceptance: ['server/internal/app/app_test.go::TestReadinessLoggedOnlyOnChange', 'server/internal/app/app_test.go::TestReadinessStateReportsOnlyChanges', 'server/internal/app/app_test.go::TestNotReady'] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
from: 'docs/assumptions/foundation.md#a7' # the answered assumption it builds (docs/assumptions/…#aN): the answer approves it
started: '2026-12-14T19:54:07.416Z'
base: ffcc2686e4f9df59160a9f154d91c655db9b50e7
built: '2026-12-14T19:56:32.589Z'
built-tree: 2472e90a71a005ae8a4f5d1b5b5db8d44333a9e3
units: [server-core]
blocked-by:
---

## Brief

At what level is a failing readiness check logged? Answer: Other: warn once when readiness changes to not-ready (naming the dependency) and info once when it is ready again; nothing on repeated probes (Wille asked for a recommendation, 2026-12-14; logs only for exceptional events: "logs should be quiet, only for exceptional events. Tracing is for request level stuff.") (Wille Faler, 2026-12-14; docs/decisions/2026-12-14-logs-only-for-exceptional-events-trace-ids-without-a-collect.md; was docs/assumptions/foundation.md#a7). Where: — built (task foundation/01 · server/internal/app/app.go (readyz)). No readiness checks exist yet (task 02 adds the database). Logging at error level on every probe would flood the logs and break the quiet-logs rule.

<!-- What to build, precisely enough for an agent that knows nothing else: the proposal's build step,
the spec sections and decisions it rests on, and what done looks like (the acceptance tests). -->

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
