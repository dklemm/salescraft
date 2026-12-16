---
title: 'Outreach rules: global read-only reference tables, workspace data in tenant tables, one SQL decision asked once per standing'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [outreach, architecture] # one or two of the spec's areas, e.g. invoicing
spec: [§3.14 R-3.14.1 to R-3.14.3, §4.4 Outreach rules]
tests: [server/internal/outreach/decide_property_test.go, server/internal/outreach/golden_test.go, server/internal/store/isolation_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/04              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task agents/04 (docs/proposals/agents.md §3.7): store the outreach rules as data, the seeded rule set and
ccTLD map, the workspaces' verified countries and their own rules, with one decision function in SQL.
The proposal leaves open how the seeded data sits next to tenant data, and how facts and the decision
split between Go and SQL.

## Decision

- The rule sets, their rules and `country_tlds` are **global tables** without row-level security, the
  same for every workspace, seeded by migration 25 and granted to `crm_app` for `SELECT` only. The
  isolation test declares them in `globalTables` with a reason, and `TestGlobalReferenceDataIsReadOnly`
  fails when the app role gains any write on them. A new rule set ships as a new `(key, version)` and a
  new migration; rows of a shipped version are never edited.
- What a workspace decides is **tenant data** with the standard policy: `outreach_settings` (which
  set; no row: the newest `default`), `outreach_verified_countries`, `outreach_workspace_rules`.
- **One SQL function** `outreach_decide(countries, channel, basis, status)` decides, reading both kinds
  under the tenant transaction's row-level security; workspace rules are matched by the same function,
  not by Go. Its order is fixed (set position, then workspace key, then country), so callers need no
  sorting of their own.
- **Facts are collected in Go** (`outreach.Collect`) with small sqlc queries in the caller's
  transaction, and the function is asked **once per standing** (a person with no relationship of their
  own may have several organisations' relationships); Go keeps each rule and country once.

## Alternatives turned down

- Copying the seeded rules into each workspace (a tenant table seeded per workspace): every workspace
  would carry a copy to migrate whenever the shipped set changes, and an app-role `UPDATE` grant would
  let a bug edit the shipped rules (docs/assumptions/agents.md#a6 says they stay as shipped).
- The decision in Go with the rules loaded into memory: two sources once the `query` views (agents/08)
  need it in SQL (E2); the proposal already turned it down.
- A set-returning SQL function that also collects the facts (country, TLD hints, relationships): one
  round trip instead of a few, but harder to test and to explain field by field; agents/08 may add one
  for its views on top of `outreach_decide`, which stays the one rule engine.
- Passing every standing to the function as arrays: the "stricter wins" union over standings is
  simplest as a loop of the same question, and a target rarely has more than one or two.