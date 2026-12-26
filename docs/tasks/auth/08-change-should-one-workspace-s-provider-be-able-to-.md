---
title: "Duplicate of auth/07 (a19 answered as a20)"
proposal: docs/proposals/auth.md
status: dropped                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oidc/, server/internal/auth/, server/internal/workspace/, server/internal/i18n/, server/internal/httpapi/, server/internal/app/, server/internal/store/, server/internal/testutil/, server/migrations/, server/internal/command/policy.go, server/internal/mcp/catalogue.go, api/, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: []               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: []               # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
from: 'docs/assumptions/auth.md#a19' # the answered assumption it builds (docs/assumptions/…#aN): the answer approves it
---

## Brief

Dropped: docs/assumptions/auth.md#a19 was answered "as A20", and auth/07 builds both answers
(docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md).

## Tests

None: nothing to build.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
