---
title: PQL rules
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/pql/, server/internal/ingest/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/07]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/pql/evaluate_test.go, server/internal/pql/commands_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T21:32:08.267Z'
base: 7e79ccdcb49e7cc59cad19d08657a89f61a8fda6
built: '2026-12-15T22:11:05.725Z'
built-tree: b554a4deb20969ee03eb027185489d787e115e1a
units: [api-contract, server-core, server-inbound, server-store, web]
blocked-by:
---

## Brief

Step 8 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

PQL rules: pure evaluator, `pql_rules`, `pql_rule.*` with re-evaluation, evaluation in `ingest.record`, queries incl. match preview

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

- `server/internal/pql/evaluate_test.go`
- `server/internal/pql/commands_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Builds on docs/assumptions/inbound.md#a10 (a match flags and scores, never qualifies) and
  docs/proposals/inbound.md §3 "PQL rules"; SPEC R-3.10.8 (rules), R-3.10.9 (evaluation),
  R-3.10.10 (queries), R-3.10.6 (ingest.record evaluates its lead), §2 (settings row), §4.4 (migration
  19), §5.3 (routes, tag `pql_rule`, `404 pql_rule_not_found`, `409 pql_rule_deleted`).
- Migration 00019: `pql_rules` (column grants: never a rule's product or line, no DELETE), index
  `leads_product`; isolation fixture and column list; constraint test
  `server/internal/store/pql_test.go`.
- `server/internal/pql`: pure `Evaluate` and `AtLeast` (exact decimal comparison, property-tested
  against math/big, fuzzed), `ValidateConditions`; commands `pql_rule.create|update|delete`, each
  re-evaluating the product's new and qualified leads; `Share`/`EvaluateLead` used by
  `ingest.record`; `Reader.Rules`, `Reader.Preview`; `crm_pql_evaluation_seconds{trigger}`.
- `server/internal/app/pql.go`: `GET /v1/products/{id}/pql-rules`,
  `GET /v1/products/{id}/pql-rules/preview?conditions=<JSON>`, the metrics middleware.
- Decisions: docs/decisions/2026-12-15-pql-evaluations-take-turns-with-rule-changes-through-a-per-p.md,
  docs/decisions/2026-12-15-pql-evaluation-metrics-reach-the-commands-through-the-reques.md,
  docs/decisions/2026-12-15-pql-thresholds-are-decimal-strings-compared-exactly-with-jso.md.
- Assumptions made where the spec was silent (marked #a96 to #a103 in the spec): signals of the
  person for the product across their leads (#a96); property_at_least reads a top-level JSON number of
  any signal of the type, ever (#a97); count windows are 24-hour periods back from the evaluation,
  future-dated signals counting (#a98); PQL writes bump no lead version (#a99); rules are deleted for
  good, a deleted rule takes no update, names are not unique (#a100); a rule change's event names each
  lead it changed (#a101); ingest evaluates its lead whatever its status (#a102); every member who
  sees the line reads the rules, the preview is for owners and admins (#a103).
