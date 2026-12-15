---
title: Capture
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/capture/, server/internal/httpapi/, server/migrations/, server/internal/store/, server/internal/app/, api/, docs/SPEC.md, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/02]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/capture/capture_test.go, server/internal/capture/basis_test.go, server/internal/httpapi/bearer_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T18:55:34.117Z'
base: 9aa1ab577f7affcbd4a9a46db5c8c8b602cab4d5
built: '2026-12-15T19:25:05.188Z'
built-tree: cb9e3ce86b10eda0c8ecb62eb66339e79fc877e1
units: [api-contract, server-core, server-inbound, server-store, web]
blocked-by:
---

## Brief

Step 4 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

Capture: `capture_tokens`, `capture_token.*`, `capture.submit`, contact-basis merge, bearer authenticator chain, per-token rate limit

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

- `server/internal/capture/capture_test.go`
- `server/internal/capture/basis_test.go`
- `server/internal/httpapi/bearer_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

Built on docs/assumptions/inbound.md#a1–#a5 (integration principals, owners and admins manage tokens,
expiry only when given, deals only with `allowDeals`, the contact-basis rule). Spec: §3.9 R-3.9.1 to
R-3.9.6, §2, §4.5, R-4.5.8, §5.3. Decisions:
docs/decisions/2026-12-15-bearer-tokens-authenticate-commands-through-a-prefix-chain-i.md,
docs/decisions/2026-12-15-capture-submit-writes-its-lead-with-its-own-query-and-crm-co.md.

Assumptions made where the spec was silent (for docs/assumptions/inbound.md):
- A repeat capture into a person's open lead leaves the lead as it is; the capture's event names it and
  lists the attribution and consent it brought as changes from null (the lead's timeline).
- A capture of an organisation alone finds the organisation's open lead without a person.
- A capture with `deal` always opens a new deal (no matching against open deals).
- The organisation's relationship gets `inbound` even when consent is recorded (consent is a person's).
- An agent's capture gives new relationships `cold` and changes no existing basis.
- `source` takes `api` (default), `manual`, `agent`, `import`; never `ingest`.
- A person's name is `name`, else `firstName lastName`, else the email address.
- A lead capture gives the person and organisation relationships with the line (lead.create does not).
- `capture.submit` answers ids only.

Conventions: tokens `crmc_` + 43 base64url; rate 60 a minute, burst 20, as a token bucket; bearer tokens
on the command routes only; `crm_capture_total{result}` counted around the REST mount; the attribution
bounded at 4000 bytes as JSON (under the table's 4096-byte CHECK).
