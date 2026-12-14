---
title: 'People, organisations, relationships'
proposal: docs/proposals/crm-core.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/migrations/, server/internal/contact/, server/internal/store/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [crm-core/03]    # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/contact/person_test.go, server/internal/contact/organisation_test.go, server/internal/contact/relationship_test.go, server/internal/contact/normalise_fuzz_test.go, server/internal/contact/scope_property_test.go, server/internal/store/isolation_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T22:35:16.687Z'
base: 1fb9c62840c01914e435cbbc539033554e6b8311
built: '2026-12-14T23:04:05.733Z'
built-tree: 666f64001dcbb8ac4fd9818e2f7419c6b06b08fc
units: [api-contract, server-core, server-crm, server-store, web]
blocked-by:
---

## Brief

Step 4 of the `crm-core` proposal (docs/proposals/crm-core.md §6), estimated 1 day:

People, organisations, relationships: migration 00007; create with dedupe, update, link, delete/restore; relationships per line; list and detail queries with filters; email/domain/country normalisation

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

- `server/internal/contact/person_test.go`
- `server/internal/contact/organisation_test.go`
- `server/internal/contact/relationship_test.go`
- `server/internal/contact/normalise_fuzz_test.go`
- `server/internal/contact/scope_property_test.go`
- `server/internal/store/isolation_test.go`

Plus the tests docs/proposals/crm-core.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

Built: migration 00007 (7 tenant tables, each with an isolation fixture), package `server/internal/contact`
(13 commands, the reader with `GET /v1/people`, `/v1/people/{id}`, `/v1/organisations`,
`/v1/organisations/{id}`, email/domain/country normalisation, `NewRefs` for the custom field validator),
spec R-3.3.1 to R-3.3.7, §4.4 "Contacts", §5.3 codes and tags. Decisions:
docs/decisions/2026-12-14-contact-dedupe-serialised-by-a-transaction-advisory-lock-per.md,
docs/decisions/2026-12-14-domains-and-email-hosts-normalised-with-golang-org-x-net-idn.md.

Conventions taken without asking:
- Create commands declare no If-Match (`VersionOf` is `NoVersion`); link and unlink carry the person's.
- Lists order by `lower(name)`, then id; the cursor is `{name, id}`; `q` is a case-insensitive substring
  match (`ILIKE`, its wildcards escaped) until search arrives with pg_trgm (crm-core/07).
- Text fields not known are `''` in the database and absent in the API; the API never answers null lists.
- A dedupe hit answers the existing record unchanged and still writes one event (`created: false`).
- Relationship events name the relationship in its line and its subject, so a hidden line's event stays
  hidden (§3.12 event lines).

Assumptions made where the spec was silent (listed by the build loop in docs/assumptions/crm-core.md):
see the builder's report; each carries an assumption marker in docs/SPEC.md §3.3 that the build loop
numbers once it lists the item.

Left for later: `server/go.mod` still marks `golang.org/x/net` `// indirect` (outside this task's paths;
`go mod tidy` moves it to the direct block).
