---
title: Ingest keys and signing
proposal: docs/proposals/inbound.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/api/generated/, server/cmd/crmd/, server/internal/activity/, server/internal/contact/, server/internal/ingest/, server/internal/config/, server/internal/httpapi/, server/migrations/, server/internal/store/, server/internal/app/, api/, deploy/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [inbound/01]     # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/ingest/signature_test.go, server/internal/ingest/endpoint_test.go, server/internal/config/config_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T12:55:29.345Z'
base: 758d386d0004a1a6e936720c6f6b20ef82ae21a8
built: '2026-12-15T13:30:40.921Z'
built-tree: f257ae830e5a146b690c2838619a50c1a2fc9326
units: [api-contract, infra, server-core, server-crm, server-inbound, server-store, web]
blocked-by:
---

## Brief

Step 6 of the `inbound` proposal (docs/proposals/inbound.md §6), estimated 1 day:

Ingest keys and signing: `ingest_keys`, `ingest_key.*`, `CRM_INGEST_KEY` and HKDF derivation, signature and window verification, `/ingest/v1/events` endpoint with batch results and rate limit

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

- `server/internal/ingest/signature_test.go`
- `server/internal/ingest/endpoint_test.go`
- `server/internal/config/config_test.go`

Plus the tests docs/proposals/inbound.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Builds on docs/assumptions/inbound.md#a1 (integration principals) and #a6 (secrets derived from
  `CRM_INGEST_KEY`); SPEC §3.10 R-3.10.1 to R-3.10.5, §4.5, §4.6, §5.3.
- Migration 00013: `ingest_keys` (salt, hint, creator, revoked/last used; the app role updates only
  `revoked_at` and `last_used_at`, never deletes); isolation fixture; constraint test.
- `server/internal/ingest`: `Secrets` (HKDF-SHA256, `crypto/hkdf`), `Sign`/`Verify`/`ParseSignatures`/
  `ParseTimestamp`, `DecodeBatch`/`DecodeEvent`, `ingest_key.create`/`ingest_key.revoke`, `Reader.Keys`,
  and the endpoint (`Endpoint`, `Describe`). The contract of `ingest.record` (`RecordInput`,
  `RecordOutput`, `ErrDuplicateEvent`) is fixed here; step 07 builds its handler (decision
  2026-12-15-the-ingest-endpoint-is-an-adapter-in-package-ingest-ingest-r.md).
- `httpapi.Exposed`: REST never routes commands needing `ingest` or `operator`; `httpapi.SpecWith`
  adds the ingest operation to `api/openapi.yaml`.
- `app.WithIngest(store, secrets)` turns ingest on for `app.Commands` and `App.MountAPI`. **Not wired in
  `crmd serve` yet** (`server/cmd/crmd/main.go` is outside this task's paths): until then ingest is off
  in the binary, which is also what an unset `CRM_INGEST_KEY` does.
- Assumptions made where the spec was silent (to be listed in docs/assumptions/inbound.md):
  `CRM_INGEST_KEY` optional, ingest off without it (marked #a22); event validation rules (#a23); the
  rate limit counts only requests whose signature matches (#a24); a key of an archived product still
  signs (#a25).
- Not done here: `web/src/api/generated/schema.ts` must be regenerated (`make gen`) for the new
  operations; `web/` is outside this task's paths.
