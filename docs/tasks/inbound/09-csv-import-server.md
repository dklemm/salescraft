---
title: CSV import server
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/csvimport/, server/internal/command/, server/internal/httpapi/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/, server/go.mod, server/internal/contact/, server/internal/testutil/, deploy/compose.yml] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/02]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/csvimport/sniff_test.go, server/internal/csvimport/plan_test.go, server/internal/csvimport/commands_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T22:36:30.040Z'
base: ed3b73a075fc4c2bfa2445175e849e19cb266d1a
built: '2026-12-15T23:18:41.425Z'
built-tree: 16aa5522ff22d72801a0c54903cf08a13d8779e0
units: [api-contract, server-core, server-inbound, server-store, web]
blocked-by:
---

## Brief

Step 9 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

CSV import server: sniffing, header synonyms, pure plan, `import.upload`/`run`/`discard`, preview query, `command.Info.MaxBody` in the REST adapter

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

- `server/internal/csvimport/sniff_test.go`
- `server/internal/csvimport/plan_test.go`
- `server/internal/csvimport/commands_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Package `server/internal/csvimport` (Sniff, SuggestMapping, CheckMapping, Plan, ParseCountry; the
  commands `import.upload`, `import.run`, `import.discard`; the Reader behind the queries), migration 20
  (`imports`), `command.Info.MaxBody` read by the REST adapter (413 descriptions now name each command's
  limit), `httpapi.QueryInfo.Conflict` (a query's 409), queries and the `crm_import_rows_total` metric
  in `server/internal/app/imports.go`. Spec: R-3.9.7 to R-3.9.11, §4.4 "Imports", §5.3.
- Decisions: strict encoding/csv with hand-written Windows-1252/UTF-16 decoding; country names from
  x/text display; rows applied through crm-core's entry points; Info.MaxBody; the preview's JSON mapping
  parameter.
- Assumptions made where the spec was silent (marked #a104 to #a118 in the spec): an open lead in the
  line means no second lead (#a104); existing relationships only get tags (#a105); empty cells never
  clear, phones are added (#a106); file organisations without a domain are shared by name, never matched
  by name in the workspace (#a107); the row's status and basis columns are its own subject's (#a108);
  no line, no relationships (#a109); agents import cold only (#a110); who reads imports (#a111); money
  and reference fields not importable (#a112); cell formats (#a113); row numbers are file lines, 1000
  errors kept (#a114); strict quotes (#a115); discarding a finished import changes nothing (#a116); 7
  days, expired lazily (#a117); tags also on leads (#a118).
- Left over: server/go.mod still marks golang.org/x/text `// indirect` (go.mod is outside this task's
  paths; `go mod tidy` in a task that owns it fixes it). A 10,000-row leads import takes about 43 s in
  the sandbox (people only: about 20 s).
