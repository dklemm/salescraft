---
title: Query groundwork and money
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/httpapi/, server/internal/money/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/10]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/httpapi/queries_test.go, server/internal/money/money_test.go, server/internal/money/money_property_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T20:31:04.122Z'
base: 351f719484479481e8f58dbc75f9cc677c18cd84
built: '2026-12-14T20:44:19.348Z'
built-tree: 12fca7a23b0baa99a18c4fdbe98985c61c0a998e
units: [api-contract, server-core, server-crm, web]
blocked-by:
---

## Brief

Step 1 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 0.5 day:

Query groundwork and money: typed query inputs (path ids, query parameters) for `httpapi.DefineQuery`, keyset paging convention; `server/internal/money` (ISO 4217 table with exponents, `Amount`, decimal, half-even `MulRound`); `GET /v1/currencies`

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

- `server/internal/httpapi/queries_test.go`
- `server/internal/money/money_test.go`
- `server/internal/money/money_property_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
- `httpapi.DefineQuery[In, Out]`: inputs are structs of `path:"…"` / `query:"…"` fields with huma's
  validation tags, described as OpenAPI parameters and validated after authentication (`422
  invalid_input` at `path.<name>` / `query.<name>`); paging by `httpapi.Page`, `httpapi.NextPage`,
  `EncodeCursor`/`DecodeCursor`/`Paginate`. Decision:
  docs/decisions/2026-12-14-query-inputs-httpapi-decodes-path-and-query-parameters-itsel.md.
- `server/internal/money`: the ISO 4217 table (List One 2026-09-17, 155 currencies), `Amount`,
  `Decimal` (own fixed-point type), `MulRound` half to even, `MulInt`, `AddMinor`, `Format`/`ParseMajor`.
  Decision: docs/decisions/2026-12-14-money-decimals-a-small-standard-library-fixed-point-type-not.md.
- `GET /v1/currencies` (tag `currency`), docs/SPEC.md §4.4 and §5.3.
- Assumed (spec marks them; to be listed in docs/assumptions/crm-core.md): the currency list leaves out
  funds codes; unknown query parameters are ignored; a path id that is not a UUID is 422.
- Not built here: the query span and latency histogram of the proposal's §3.8 (no step names them).
