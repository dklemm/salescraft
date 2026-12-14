---
title: 'Change: Is CRM_BASE_DOMAIN required in single-workspace (self-hosting) mode too → No: exactly one of CRM_BASE_DOMAIN or '
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/config/, server/internal/app/, server/internal/testutil/, server/internal/auth/] # the paths this task changes; nobody else edits them meanwhile
depends-on: []               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: []               # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
from: 'docs/assumptions/foundation.md#a2' # the answered assumption it builds (docs/assumptions/…#aN): the answer approves it
started: '2026-12-14T19:40:04.474Z'
base: c1bfef43e14d75a025db570fe16bb4255040a8a7
built: '2026-12-14T19:48:28.973Z'
built-tree: feb6884405fb97e7ca203d82348bf91cad10f54c
units: [server-auth, server-core]
blocked-by:
---

## Brief

Is CRM_BASE_DOMAIN required in single-workspace (self-hosting) mode too? Answer: No: exactly one of CRM_BASE_DOMAIN or CRM_SINGLE_WORKSPACE (Wille, 2026-12-14: "no"). In single-workspace mode, links in emails take their origin from a public-URL setting (e.g. `CRM_PUBLIC_URL`), required in that mode; and emails written to stdout without SMTP go to plain stdout, never through the structured logs or OTLP, since they carry invite and reset tokens (both agreed: "ok on all") (Wille Faler, 2026-12-14; docs/decisions/2026-12-14-configuration-database-required-one-of-base-domain-or-single.md; was docs/assumptions/foundation.md#a2). Where: — built (task foundation/01 · server/internal/config/config.go). Q3 settled subdomain routing when hosted and a single-workspace mode by config, but not whether a base domain is still needed in that mode.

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

- `config.Load` and `config.LoadLinkOrigin` share one rule (`checkMode` in
  `server/internal/config/config.go`): exactly one of `CRM_BASE_DOMAIN` and `CRM_SINGLE_WORKSPACE`;
  `CRM_PUBLIC_URL` required with `CRM_SINGLE_WORKSPACE`. Neither set reports `config.ErrNoLinkOrigin`.
- Assumed: `CRM_PUBLIC_URL` set in hosted mode is refused rather than ignored (docs/assumptions/foundation.md#a59); the conflict error names `CRM_SINGLE_WORKSPACE` (#a60).
- R-4.5.14's fallback of links to `https://<CRM_BASE_DOMAIN>` (A39) can no longer arise from configuration;
  the spec says so. `auth.Origins.Origin` still holds the fallback branch (outside this task's paths).
- Needs a one-line change outside this task's paths: `TestConfigAppliesOverrides` in
  `server/internal/testutil/logs_test.go` overrides `CRM_SINGLE_WORKSPACE` on top of the test
  environment's `CRM_BASE_DOMAIN`, now refused; it must also clear `CRM_BASE_DOMAIN` and set
  `CRM_PUBLIC_URL`.
