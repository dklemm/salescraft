---
title: 'Change: Which configuration variables are required at start → Other: "DB password at least. We should also allow email t'
proposal: docs/proposals/foundation.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/config/, server/internal/app/, server/cmd/] # the paths this task changes; nobody else edits them meanwhile
depends-on: []               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: []               # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
from: 'docs/assumptions/foundation.md#a1' # the answered assumption it builds (docs/assumptions/…#aN): the answer approves it
---

## Brief

Which configuration variables are required at start? Answer: Other: "DB password at least. We should also allow email to be piped to stdout/logs if we don't have it configured." (Wille, 2026-12-14) CRM_DATABASE_URL is required; CRM_SMTP_URL is optional: without it, outgoing emails are written to stdout instead of sent, with a warning at start that email is not configured. CRM_SESSION_KEY stays required (sessions can't be signed without it). (Wille Faler, 2026-12-14; docs/decisions/2026-12-14-configuration-database-required-one-of-base-domain-or-single.md; was docs/assumptions/foundation.md#a1). Where: — built (task foundation/01 · server/internal/config/config.go (Load); docs/SPEC.md §4.6 configuration table). The brief lists the variables but not which are required. Nothing uses the database, SMTP or session key yet, but the deployment always sets them, and Q2 settled that SMTP is part of v0.1.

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
