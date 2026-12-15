---
title: Inbound (leads inbox, CSV import, capture API, product ingest, PQL rules, prospect lists, logged touches)
status: building             # proposal | accepted | building | built | dropped
date: 2026-12-14
area: [inbound, outbound]
decisions: [docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md, docs/decisions/2026-12-14-visual-direction-crisp-and-modern-design-system-light-and-da.md]                # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

Wille Faler, 2026-12-14, after seeing the foundation running: "build the entire scope of the app, using
discipline", and "the look-and-feel is a bit uninspiring. Can we make it more attractive?" He chose "All
of v0.1.0" and "Accept with recommendations" (docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md).
This is the third of the five v0.1.0 proposals (after `design-system` and `crm-core`, before `agents` and
`reports`): everything that brings prospects *into* the CRM and the first outbound work on them, per
docs/SPEC.md §3.5, §3.9, §3.10, §3.11 and §7 "Leads inbox, CSV import, capture API, product ingest API,
simple PQL rules" and "ProspectLists and logged outbound touches". It is accepted with its recommended
answers; each answer becomes an assumption in `docs/assumptions/inbound.md` for Wille to confirm or
change by ticking.

## Summary

- **Leads inbox** per business line (§3.5, §5.1): leads with source, status, target pipeline, linked
  person and organisation, score, PQL flag, attribution and signals; triage by keyboard (qualify,
  disqualify with a reason, convert to a deal, assign); conversion creates the deal through crm-core's
  deal creation in the same transaction.
- **Capture API** (§3.9): one idempotent command, `capture.submit`, that matches or creates the person
  and organisation, creates a lead (or, if the token allows, a deal in a given pipeline and stage), and
  records tags, owner, custom fields, attribution (UTM, page URL) and consent. It authenticates with a
  **capture token** scoped to one business line: shown once, stored as its SHA-256, never logged.
- **Integration principals**: capture tokens and ingest keys act as a new actor kind, `integration`,
  whose scope is a list of command names; the command layer gains one check for it. The `agents`
  proposal builds agents' own API tokens on the same bearer authenticator.
- **Product-led ingest** (§3.10): `POST /ingest/v1/events`, signed with HMAC-SHA256 per ingest key, a
  5-minute replay window and the client's event id for idempotency; each event matches or creates the
  person, records a **signal**, and creates or updates the product line's lead. The HMAC secret is
  derived from a server key and never stored (§3 "Secrets").
- **PQL rules** (D16): per product, "all of these conditions" over the person's signals (an event
  happened; a property ≥ a number; at least N events of a type in D days), evaluated by a pure function
  on every ingest and on every rule change; a match flags the lead as PQL with the rule's score.
- **CSV import** of people, organisations or leads: upload, column mapping suggested from the headers
  (in the 12 languages), a dry run that shows what each row will do, then one command that applies it;
  dedupe by email and domain; a contact basis chosen for the whole file.
- **ProspectLists and logged touches** (§3.11): lists per line with a status per member, `touch.log`
  (an outbound activity on a channel). Both are **outreach commands**: their inputs say whom they reach
  and on which channel, so the `agents` proposal's outreach-rule check (§3.14) applies to them without
  changing them; until then they run unchecked.
- **Web**: Leads inbox, Import wizard, Lists, Settings › Integrations (capture tokens, ingest keys,
  PQL rules), each with an empty state that leads to the first action; 12 locales; Playwright journeys.
- **Effort**: 12 steps, about 10–11 days of agent build time, in the order of §6.

## Assumptions

Each is also a question in §Q; the recommended option is what will be built unless answered otherwise.

- Capture tokens and ingest keys are integration principals built here, not agents (Q1); owners and
  admins manage them (Q2); capture tokens do not expire unless given an expiry (Q3); a capture token
  creates leads only unless it is allowed deals (Q4).
- A captured or ingested contact without recorded consent gets the contact basis `inbound`, and capture
  never weakens an existing basis (Q5).
- Ingest secrets are derived from a new server key, `CRM_INGEST_KEY`, so the database holds nothing that
  verifies a signature (Q6).
- One lead per person and product; later signals go to that lead whatever its status (Q7). The
  organisation comes from the event's organisation fields, not from the email's domain (Q8).
  `subscribed` and `cancelled` move the relationship to `customer` and `former` (Q9).
- A PQL rule match flags and scores the lead but does not change its status (Q10).
- A CSV import asks for one contact basis for the whole file, preselected `cold` (Q11); duplicates fill
  empty fields only (Q12).
- Disqualification takes a reason from a fixed list plus an optional note (Q13).
- Logging a touch for a member of a ProspectList sets their status to `contacted` (Q14).

## Purpose fit

Moves the success measure "a lead from a signup form or a product event lands in the right inbox
within seconds" directly (capture and ingest run synchronously, one command each), and "the team uses
it daily instead of Pipedrive or spreadsheets" (CSV import is how the spreadsheets get in; the inbox is
the daily triage view). It keeps "no outreach is ever recorded that breaks a jurisdiction rule"
reachable by making every outreach command declare its targets for the rule check. The parity measure
(E11) holds: every command is in the registry, so the `agents` proposal exposes it over MCP.

Non-goals touched: "marketing automation, landing pages, newsletters: we take their leads in". Capture
is exactly the "take their leads in" side; no form builder, no public form endpoint (docs/decisions/2026-12-14-initial-product-decisions.md,
"Inbound from other apps goes through an API"), no sending.

## 1. Current state

- The command layer runs typed commands with one event each, an authorisation chain of checks and
  idempotency keys (`server/internal/command/layer.go:91`, `checks.go:17`). Actors are `user`, `agent`
  or `system` (`server/internal/command/actor.go:16`); `events.actor_kind` and
  `idempotency_keys.actor_kind` are CHECKed to those three (`server/migrations/00002_events.sql:12,30`).
- Inputs naming business lines implement `command.LineScoped` (`command.go:67`); outputs holding
  secrets implement `EventResult`, inputs `EventArguments` (`command.go:79-93`): what a capture token or
  an import's file content needs.
- Tokens: 256-bit random, base64url, SHA-256 at rest (`server/internal/auth/token.go:13-30`); a
  per-key limiter (`server/internal/auth/ratelimit.go:43`).
- REST: every command is `POST /v1/commands/<name>`, queries `GET /v1/<resource>` answering an object
  (docs/decisions/2026-12-14-query-routes-are-get-v1-resource-answering-an-object-defined.md); the
  request's workspace comes from the host (`server/internal/httpapi/auth.go:45`); requests are
  authenticated by session cookie only (`auth.go:66`). Command bodies are limited to 1 MiB (§5.3).
- Web: features in `web/src/features/{auth,members,shell}`, catalogues per area in
  `web/src/i18n/locales/<locale>/`.
- From the proposals before this one (not built yet): `design-system` (tokens, components, kanban
  primitives, the Playwright suite), `crm-core` (business lines with currency, products, pipelines and
  stages, people, organisations, relationships with contact basis, dedupe and merge, deals, activities,
  notes, Today, custom fields, the audit trail, search). This proposal uses crm-core's match-or-create
  for people and organisations, its relationship upsert, its deal creation and its activity creation as
  Go functions called inside the command's transaction, never through REST.
- Missing: leads, signals, capture, ingest, import, prospect lists, touches; any principal other than a
  signed-in person.

## 2. Requirements and sources

- **HMAC**: HMAC-SHA256 (RFC 2104; FIPS 198-1), compared in constant time (`crypto/hmac.Equal`). Signing
  `timestamp + "." + body` with a tolerance of 300 s follows the widespread webhook pattern (Stripe,
  "Check the webhook signatures", tolerance 5 minutes) **(verify)** the current Stripe documentation
  before step 06, only as a reference for the scheme, not a dependency.
- **CSV**: RFC 4180 (quoted fields, CRLF or LF, embedded newlines) **(verify)**; spreadsheet exports in
  continental Europe use `;` as delimiter and often a UTF-8 BOM (Microsoft Excel "CSV UTF-8") **(verify)**;
  Windows-1252 files from older Excel are common.
- **CSV injection** when a CSV is exported again: not applicable here (we only import); imported values
  starting with `=`, `+`, `-`, `@` are stored as text and rendered as text (OWASP "CSV Injection")
  **(verify)**.
- **Consent**: under GDPR Art. 7(1) the controller must be able to demonstrate consent, so capture
  stores the wording shown, the time and the source (page URL) **(verify)** against the regulation's text.
- **UTM parameters**: `utm_source`, `utm_medium`, `utm_campaign`, `utm_term`, `utm_content` (Google
  Analytics "Collect campaign data with custom URLs") **(verify)**.
- **Countries**: ISO 3166-1 alpha-2 (crm-core stores countries in that form); import accepts alpha-2,
  alpha-3 and country names in the 12 locales' languages (CLDR, via `golang.org/x/text/language/display`
  if crm-core has not chosen otherwise) **(verify)** the package's coverage of the 12 languages.
- **Secrets**: capture tokens and ingest secrets are shown once, kept only in a form that cannot be
  turned back into them, and never appear in logs, traces, metric labels, events or idempotency results
  (CLAUDE.md "Observable, with quiet logs"; §4.5 "API tokens: shown once, stored hashed").

## 3. Design

### Data model

New goose migrations, numbered after crm-core's. Every table below is a tenant table: `workspace_id`,
`UNIQUE (workspace_id, id)` (as the primary key), `CALL app_enable_tenant_rls(...)`, composite foreign
keys `(workspace_id, <x>_id)`, UUIDv7 ids checked by `uuid_extract_version(id) = 7`, a fixture in the
isolation test, and grants only for what the commands do (no DELETE where rows are soft-deleted or
append-only).

- **Actor kind `integration`**: the CHECKs on `events.actor_kind` and `idempotency_keys.actor_kind` gain
  `'integration'`.
- `leads`: `business_line_id`, `title` (1–200), `source` (`manual|import|ingest|agent|api`), `status`
  (`new|qualified|disqualified|converted`), `target_pipeline_id` (nullable; a pipeline of the same line,
  enforced by a composite FK to `pipelines (workspace_id, business_line_id, id)`), `person_id`,
  `organisation_id` (at least one, CHECK), `product_id` (set for ingest leads), `owner_id` (membership's
  user, nullable), `score` (0–100, nullable, set by a person or an agent), `score_by` (actor kind and
  id), `pql_rule_ids uuid[]` and `pql_score` (0–100, nullable; written only by rule evaluation),
  `disqualify_reason` (one of the codes in Q13) and `disqualify_note` (≤ 1000), `converted_deal_id`,
  `attribution jsonb` (UTM fields, page URL, referrer; ≤ 4 KiB), `consent jsonb` (wording ≤ 2000,
  given_at, source URL), `tags text[]`, custom fields (crm-core's storage, entity type `lead`),
  `version`, `created_at`, `updated_at`, `deleted_at`. CHECKs tie status to its fields: `converted` ⇔
  `converted_deal_id` set; `disqualified` ⇔ reason set. Indexes on `(workspace_id, business_line_id,
  status, created_at)` and `(workspace_id, person_id)`. A partial unique index keeps one lead per person
  and product (`WHERE product_id IS NOT NULL AND deleted_at IS NULL`; Q7).
- `capture_tokens`: `name`, `business_line_id`, `allow_deals boolean`, `token_hash bytea` (SHA-256,
  UNIQUE), `token_hint` (the last 4 characters, for recognising it), `created_by`, `created_at`,
  `expires_at` (nullable), `revoked_at`, `last_used_at` (written at most every 5 minutes, like sessions).
- `ingest_keys`: `product_id`, `name`, `salt bytea` (32 random bytes), `secret_hint` (last 4 characters),
  `created_by`, `created_at`, `revoked_at`, `last_used_at`. At most two unrevoked keys per product, so a
  key can be rotated without downtime (*convention*).
- `product_users`: `product_id`, `external_user_id` (≤ 200), `person_id`; UNIQUE `(workspace_id,
  product_id, external_user_id)`: the product's own user id is how later events find the person, even
  after the email changes.
- `signals` (append-only: SELECT, INSERT): `product_id`, `person_id`, `lead_id`, `type`
  (`signup|activated|usage|trial_started|trial_ending|subscribed|cancelled` or a custom type matching
  `^[a-z][a-z0-9_.]{0,63}$`), `external_event_id` (≤ 200), `properties jsonb` (≤ 16 KiB, an object),
  `occurred_at` (the client's), `received_at`, `ingest_key_id`. UNIQUE `(workspace_id, product_id,
  external_event_id)`: the event id makes ingest idempotent beyond the 24 h of idempotency keys.
  Index `(workspace_id, person_id, product_id, type, occurred_at)` for PQL evaluation.
- `pql_rules`: `product_id`, `name` (1–100), `score` (1–100), `conditions jsonb` (validated in Go
  against a closed schema: `{kind: "event", type}`, `{kind: "property_at_least", type, property, value}`,
  `{kind: "count_at_least", type, count, withinDays}`; 1–10 conditions), `active`, `version`,
  `created_at`, `deleted_at`.
- `imports`: `kind` (`people|organisations|leads`), `business_line_id` (required for leads, and for any
  import that sets a relationship), `file_name`, `content bytea` (the uploaded file, ≤ 5 MiB, deleted
  when the import runs or after 7 days, whichever comes first: lazily, when the workspace uploads its
  next import, and by `import.discard`), `content_sha256`, `delimiter`, `encoding`, `header text[]`,
  `row_count`, `status` (`uploaded|done|discarded|expired`), `result jsonb` (counts and per-row errors
  without values: row number, column, code), `created_by`, `created_at`, `expires_at`, `version`.
- `prospect_lists`: `business_line_id`, `name` (1–100, unique per line case-insensitively), `description`
  (≤ 2000), `channel` (`email|phone|linkedin|sms`, the channel the list is worked on; §3.14's channels),
  `owner_id`, `version`, `created_at`, `archived_at`.
- `prospect_list_members`: `list_id`, `person_id` or `organisation_id` (exactly one, CHECK), `status`
  (`to_contact|contacted|replied|converted|excluded`), `excluded_reason` (≤ 500), `added_by`,
  `added_at`, `status_changed_at`, `version`; UNIQUE per list and person / organisation.

### Integration principals and the command layer (step 01)

- `command.ActorIntegration` (`integration`): an actor with no role, a single business line
  (`OnlyLines(line)`) and a `Scope`, the command names it may run. `Allowed` grants an integration
  actor `PermData` and the new `PermIngest` only; a new check in `DefaultChecks`, `IntegrationScope`,
  refuses any command outside the scope with `403 forbidden` (the detail names the command, never the
  token). `PermIngest` is held by no role and no agent; like `operator`, no REST command route exposes
  commands that need it (`ingest.record` runs only from the ingest endpoint).
- **The outreach hook**: `command.OutreachScoped`, implemented by an outreach command's input:
  `Outreach() []OutreachTarget` with `{BusinessLine, Person or Organisation, Channel}`, and an optional
  `OutreachOverride` (`reason`, 1–1000) field type that inputs embed. This proposal adds no check that
  reads them: the `agents` proposal adds the outreach-rule check to the chain (§3.14) and makes the
  override do something. A registry test lists the outreach commands (`touch.log`,
  `prospect_list.add_members`) and fails when one does not implement `OutreachScoped`, so the hook
  cannot be forgotten. Until the rule check exists the UI shows no eligibility and the API accepts and
  records the override reason in the event.

### Leads (§3.5; step 02)

Package `server/internal/lead`. Commands (permission `data`, line-scoped; a lead in a line the actor
cannot see answers `404 lead_not_found`, R-2.6):

| Command | Does | Event entities |
|---|---|---|
| `lead.create` | person and/or organisation (existing ids, or new ones through crm-core's match-or-create), line, title (default: the person's name, else email, else the organisation's name), target pipeline, owner, tags, custom fields, source `manual` (people) or `agent` (agents) | lead, person, organisation |
| `lead.update` | title, target pipeline, owner, tags, custom fields (`If-Match`) | lead |
| `lead.set_score` | score 0–100 or null, with who set it | lead |
| `lead.qualify` | `new` → `qualified` | lead |
| `lead.disqualify` | `new`/`qualified` → `disqualified`, reason code + note | lead |
| `lead.reopen` | `disqualified` → `new` | lead |
| `lead.convert` | `new`/`qualified` → `converted`: creates the deal through crm-core's deal creation (pipeline: the input's, else the target pipeline, else the line's first; stage: the input's, else the first; title, value fields per motion type, owner, person and organisation from the lead) and links it; the relationship for the line is created if missing (status `prospect`) | lead, deal, person, organisation |
| `lead.delete` / `lead.restore` | soft-delete and restore (§3.12) | lead |

Status changes are a small pure transition table (`lead.Transition(from, command) (to, error)`),
property-tested; a wrong transition is `409 lead_status_conflict` with the current status in the detail.
Queries: `GET /v1/leads` (`line`, `status`, `pql`, `owner`, `q`, `cursor`; newest first, PQLs first
within `new`; 50 per page), `GET /v1/leads/{id}` (with person, organisation, attribution, consent,
custom fields and the last 50 signals), `GET /v1/leads/counts` (per line and status, for the nav badge).
crm-core's record timeline and global search are extended with leads and signals through their
registration points.

### Capture (§3.9; step 04)

- Commands (permission `settings`, Q2): `capture_token.create` (`name`, `businessLineId`, `allowDeals`,
  optional `expiresAt`) returns the token once (`crmc_` + 43 base64url characters, so secret scanners
  can recognise it, *convention*); its `EventResult` keeps only id, name, line, hint.
  `capture_token.revoke`, `capture_token.rename`. Query `GET /v1/capture-tokens` (no hash, no token).
- `capture.submit` (permission `data`; people and agents may call it too, it is a convenience over the
  lead and person commands): `businessLineId`; `person` (`email` required unless `organisation` is
  given; name, first and last name, phone, title, country); `organisation` (name, domain, country);
  either `lead` (`targetPipelineId`, `title`) or `deal` (`pipelineId`, `stageId`, title, motion fields),
  not both, deal only if the token allows deals (`403 forbidden` otherwise); `tags`, `ownerEmail` (a
  member with access to the line, else `422`), `customFields` by key, `source` (default `api`),
  `attribution` (the five UTM fields, `pageUrl`, `referrer`), `consent` (`wording`, `givenAt`,
  `sourceUrl`). Idempotent by the `Idempotency-Key` header (callers send their form submission's id) and
  by dedupe: the person by email, the organisation by domain (crm-core's rule); a second capture for a
  person who has an open lead in the line adds attribution to the timeline and returns that lead
  (`created: false`) instead of a second lead (*convention*, reversible).
- **Contact basis** (Q5): consent given → `consent`; else a new relationship gets `inbound`; an existing
  basis is never weakened (order `cold` < `inbound` < `referral`, `consent`, `existing_customer`; only
  `cold` is raised to `inbound`) and a `do_not_contact` status is never changed.
- **Authentication**: `Authorization: Bearer crmc_…` on the workspace's host. The httpapi authenticator
  becomes a chain: a bearer token is looked up by prefix (`crmc_` here; the `agents` proposal adds its
  own prefix) in the request's tenant transaction by its hash; unknown, revoked or expired is `401
  unauthenticated` (one code, no hint which). Bearer requests need no CSRF token and carry no cookies.
  Limited per token (60 requests a minute, burst 20, *convention*) with `429 too_many_attempts` and
  `Retry-After`. The token never reaches logs or spans: the actor id (the token's id) does.

### Product-led ingest (§3.10; steps 06–07)

- **Ingest keys** (permission `settings`): `ingest_key.create` (`productId`, `name`) returns the key id
  and secret once (`crmi_` + 43 characters); `ingest_key.revoke`; query
  `GET /v1/products/{id}/ingest-keys`.
- **Secrets** (Q6): an HMAC verifier needs the secret itself, so "hashed at rest" in the usual sense
  cannot work for ingest. The secret is instead *derived*: `secret = HKDF-SHA256(CRM_INGEST_KEY, salt,
  "crm ingest v1" ‖ workspace_id ‖ key_id)`; the database keeps the salt only, so a copy of the
  database (a backup, a leaked dump) verifies nothing and signs nothing. `CRM_INGEST_KEY` is a new
  required setting (32+ random bytes, base64, like `CRM_SESSION_KEY`; validated at start, never printed),
  added to `deploy/.env.example`, the smoke stack and the operator's guide. Rotating it invalidates
  every ingest key, which the guide says.
- **Endpoint** `POST /ingest/v1/events` on the workspace's host (outside `/v1` so it is versioned on its
  own and not mistaken for the session API; described in `api/openapi.yaml` by a hand-written huma
  operation, like the auth routes). Headers: `X-CRM-Key-Id: <uuid>`, `X-CRM-Timestamp: <unix seconds>`,
  `X-CRM-Signature: v1=<hex HMAC-SHA256(secret, timestamp "." raw body)>` (several `v1=` values allowed
  for rotation). Body ≤ 1 MiB: `{"events": [...]}`, 1–100 events, each `{id, type, occurredAt, user:
  {externalId, email, name}, organisation: {name, domain, country}, properties}`. Checked before any
  parsing of the events: key exists and is unrevoked, signature matches (constant time), timestamp
  within ±300 s; any failure is `401 ingest_signature_invalid` or `401 ingest_timestamp_out_of_window`
  (no hint which key part failed). Each event then runs as its own `ingest.record` command as the
  integration actor of the key (scope `ingest.record`, the product's line), so one bad event does not
  fail the batch; the answer is `200 {results: [{id, status: created|duplicate|invalid, leadId,
  personId, problem}]}`. A duplicate event id answers `duplicate` and changes nothing. Limited per key
  (600 requests a minute, *convention*).
- **`ingest.record`** (permission `ingest`): finds the person by `product_users`, else by email
  (crm-core's match), else creates them; records `product_users`; the organisation by its domain if the
  event names one (Q8); the relationship for the product's line (basis `inbound` when new, Q5;
  `subscribed` → status `customer`, `cancelled` → `former`, Q9); the signal; the lead (Q7: the person's
  lead for this product if any, whatever its status, else a new one with source `ingest`, title from the
  person and the product); then PQL evaluation for that lead. Signal properties and names are stored
  text: data, never instructions (§3.13); they are size-limited and rendered as text.

### PQL rules (D16; step 08)

- Package `server/internal/pql`: `Evaluate(rules []Rule, signals []Signal, now time.Time) Result` is pure
  (matched rule ids, score = the highest matched rule's score). Commands (permission `settings`):
  `pql_rule.create`, `pql_rule.update` (`If-Match`), `pql_rule.delete`. Each re-evaluates the product's
  leads that are `new` or `qualified` in the same transaction (bounded: a small team's product has at
  most thousands; *convention*, with a metric of the time it takes), and `ingest.record` re-evaluates
  its lead. A lead's PQL flag is what its last evaluation said: there is no nightly job in v0.1, so
  time-window conditions are checked when an event arrives, which is when they can first become true
  (*convention*, said in the rule editor: "checked when a new event arrives").
- A match sets `pql_rule_ids` and `pql_score`; it does not qualify the lead (Q10). The inbox shows a
  "PQL" badge with the rule names and sorts PQLs first among new leads.

### CSV import (step 09)

- Package `server/internal/csvimport`: `Sniff(raw) (encoding, delimiter, header, rows)` detects UTF-8
  (with or without BOM) or Windows-1252, and `,` `;` or tab; `SuggestMapping(header)` maps headers to
  fields by a synonym table in data (`email`, `e-mail`, `mail`, `courriel`, `correo`, `sähköposti`,
  `firma`, `société`, `empresa`, `företag`, …; in the 12 locales' languages, *convention*); `Plan(rows,
  mapping, options, lookups) []RowPlan` is pure: per row, `create`, `update` (empty fields filled,
  Q12), `unchanged`, `skip` (duplicate within the file: first wins) or `error` (column, code:
  `invalid_email`, `invalid_country`, `missing_identity`, `custom_field_invalid`, …). The dry run and
  the run use the same `Plan`, so the preview is what happens.
- Mapping targets: person (email, name, first name, last name, phone, title, country), organisation
  (name, domain, country), lead (title, score), relationship (status, tags), and any custom field by key;
  or ignore.
- Commands (permission `data`): `import.upload` (`kind`, `businessLineId`, `fileName`, `content`; up to
  5 MiB and 10,000 rows, *convention*): its `EventArguments` record name, size, SHA-256 and row count,
  never the content, which holds personal data the append-only log could not erase (§3.15). It needs a
  body limit above 1 MiB: `command.Info.MaxBody` (default 1 MiB), honoured by the REST adapter.
  `import.run` (`importId`, `mapping`, `contactBasis` (Q11), `duplicates` (`fill_empty` default,
  `skip`, `overwrite`; Q12), relationship status (default `prospect`), tags for every row) applies the
  plan in one transaction with one event (counts and the ids created or updated), deletes the content,
  and keeps the per-row errors (row number, column, code; no values). `import.discard`. Queries
  `GET /v1/imports/{id}` and `GET /v1/imports/{id}/preview?mapping=…` (the dry run: counts and the first
  200 row plans), `GET /v1/imports` (the last 20).
- Leads imported get source `import`; rows that only match existing people still get a lead.

### ProspectLists and logged touches (§3.11; step 11)

Package `server/internal/prospect`. Commands (permission `data`, line-scoped):
`prospect_list.create`, `prospect_list.update` (name, description, channel, owner), `prospect_list.archive`
/ `unarchive`; `prospect_list.add_members` (people and/or organisations, up to 500 at once; an outreach
command: its targets are each member on the list's channel), `prospect_list.remove_members`,
`prospect_list.set_member_status` (bulk, up to 500; `excluded` needs a reason); `touch.log` (an outbound
touch: `channel`, `person` or `organisation`, line, `occurredAt` (default now), `summary` (≤ 2000), an
optional list: creates a done crm-core activity of the matching type (`email`, `call`, or the custom
types `linkedin`/`sms` that this step registers) with direction outbound, and sets the list member's
status to `contacted` when it was `to_contact`, Q14). Both outreach commands implement
`OutreachScoped`. Queries: `GET /v1/prospect-lists` (`line`; with counts per status),
`GET /v1/prospect-lists/{id}/members` (`status`, `cursor`).

### Web (steps 03, 05, 10, 12; on the design-system components)

- **Leads** (`/leads`, nav item with a badge of new leads in the selected line): a dense table on
  desktop, cards at phone width; status tabs (New, Qualified, Disqualified, Converted, All), filters
  (PQL, owner, source), search. Keyboard triage: `j`/`k` move, `Enter` opens the side drawer, `q`
  qualify, `d` disqualify (reason picker), `c` convert, `a` assign, `n` new lead, `/` search; every
  action also has a button and a command-palette entry. The drawer shows person and organisation (links
  to their pages), score (editable), PQL rules matched, attribution, consent, signals as a timeline,
  notes and activities (crm-core's components). **Convert dialog**: pipeline, stage, title, value fields
  of the pipeline's motion type (crm-core's deal form), then "Open deal". Optimistic updates with
  rollback on `409`; the version travels as `If-Match`.
- **Empty inbox**: "No leads yet in <line>", with three actions: "Add a lead", "Import a CSV", "Connect a
  form or product" (opens Settings › Integrations).
- **Import** (`/import`, also from the Leads and People headers): 1 drop or choose a file and what it
  holds (people, organisations, leads; the line); 2 mapping (suggested, each column with three sample
  values; required fields marked); 3 dry run (counts as tiles: create, update, unchanged, skipped,
  errors; the error rows with row number and reason; the contact basis choice with a short explanation
  of what it means for outreach); 4 run and result (links to the leads or people created). The upload
  stays on the server, so a reload resumes at step 2.
- **Settings › Integrations** (owners and admins): capture tokens (create: name, line, allow deals,
  expiry; the token shown once in a copy field with a ready `curl` example and the warning that it will
  not be shown again; revoke with confirmation; last used), products' ingest keys (the same pattern,
  with the signing scheme and a short example in shell and Node), PQL rules per product (a condition
  builder over the three kinds; preview of how many current leads would match, from a query).
- **Lists** (`/lists`): lists of the selected line with per-status counts; a list page with the members
  table, bulk status change, add members (search people and organisations, or from a saved filter of
  crm-core's people list), and "Log touch" per row. "Log touch" is also on person and organisation
  pages and in the lead drawer.
- **Localisation**: new catalogues `leads.json`, `import.json`, `integrations.json`, `lists.json` in all
  12 locales, written per CLAUDE.md "Translations are written for the market" (formal German and French,
  de-CH without "ß"); enum labels (statuses, sources, reasons, signal types, channels) translated;
  dates and numbers through `Intl`. Import header synonyms are server data, not UI text.

### Observability

Spans for `ingest.batch` (events, key id) and per command (from the layer); metrics
`crm_ingest_events_total{result}`, `crm_ingest_rejected_total{reason}`, `crm_capture_total{result}`,
`crm_import_rows_total{outcome}`, `crm_pql_evaluation_seconds`; labels never hold emails, names, token
or key material, or workspace slugs. Rejected signatures, duplicates, invalid rows and rate limits are
expected outcomes: counted, never logged at error level. The ingest endpoint's errors are problem+json
with `traceId`.

## 4. Options considered

- **Capture as an agent with an API token** (wait for the `agents` proposal): turned down; agents come
  after inbound, a form backend is no agent (no policy, no Proposals), and its token must be able to do
  one thing in one line. The bearer authenticator built here is the one agents' tokens join.
- **A public form endpoint with publishable keys**: turned down in the initial product decisions ("Inbound from
  other apps goes through an API"); capture runs from a server.
- **Ingest secrets encrypted at rest (AES-GCM under a server key)**: works, but stores ciphertext that a
  key compromise plus a dump reveals; derivation stores nothing secret and needs no ciphertext column.
- **Asymmetric signatures (Ed25519, public key stored)**: the strongest at rest, but the spec names
  HMAC (§3.10, §4.5) and HMAC is what every product backend can do in one line. Revisit if a customer
  asks.
- **Ingest through a job queue (River)**: turned down for v0.1: synchronous commands land a lead "within
  seconds" without another moving part (E1); a batch of 100 events fits a request.
- **Parsing the CSV in the browser and sending JSON rows**: turned down: business logic (dedupe,
  validation, country names) would sit in the client (CLAUDE.md "Clients contain no business logic").
- **Import as one command per row**: turned down: 10,000 events and no all-or-nothing; one command with
  one event and the counts is the import as people think of it.
- **PQL rules as a small expression language**: turned down for v0.1: three condition kinds cover
  "activated and ≥ 3 seats"; agents set scores for anything richer (D16).

## 5. Tests and verification

- **Unit and property (rapid)**: lead transitions (every sequence of commands keeps the status CHECKs
  true); contact-basis merging (never weakens, `do_not_contact` untouched); PQL `Evaluate` (monotone in
  signals for `event` and `property_at_least`; window boundaries; score = max); import `Plan`
  (deterministic, row order kept, a file of duplicates yields one create); HMAC verification (a signed
  body verifies, any changed byte or timestamp outside ±300 s does not).
- **Fuzz (`testing.F`)**: `Sniff` and the CSV reader (never panic, round-trip of quoted fields), the
  signature header parser, the bearer token parser, the ingest body decoder.
- **Real Postgres** (testcontainers, as today): every command's happy path and each refusal with its
  code; capture idempotency (same key → same result, no second event) and dedupe; ingest duplicates by
  event id; conversion creates exactly one deal; import of 10,000 rows within the time limit of a test;
  the import content is gone after `import.run`.
- **Cross-tenant isolation**: the generated test covers every new table (a fixture each); plus a
  capture token and an ingest key of workspace A presented on B's host are `401`.
- **Line access**: a member restricted to line X never sees, changes or counts a lead, list or import
  of line Y (property test over the queries, extending foundation's).
- **Secrets**: tests that the token and secret appear in the create command's answer only: not in the
  event, the idempotency result, any log line (the test log handler), any span attribute, or a replay;
  a test that the database holds no column from which a request can be signed.
- **E11 / outreach hook**: every new command is in `api/openapi.yaml`; outreach commands implement
  `OutreachScoped`; `ingest.record` has no REST command route.
- **Web (Vitest)**: inbox keyboard triage, convert dialog per motion type, import wizard steps and error
  display, token shown-once flow, list bulk actions; catalogue parity across the 12 locales.
- **Playwright** (`make e2e`, design-system's suite): journeys "add, qualify and convert a lead",
  "import a CSV with a dry run", "create a capture token and capture a lead with it" (the browser test
  calls the API with the token from the copy field), "create an ingest key, send a signed event, see the
  PQL lead", "build a list and log a touch"; console errors fail the run.
- **Smoke** (`make smoke`): with the stack up, create a capture token, `curl` a capture, send a signed
  ingest event, and find both leads in `GET /v1/leads`.

## 6. Build steps

crm-core's step numbers are assumed (`crm-core/03` people, organisations and relationships with dedupe;
`crm-core/05` deals; `crm-core/07` activities and notes; `crm-core/08` custom fields; `crm-core/12` its
last step, the web views); the planner maps them to crm-core's real steps when both are accepted.

| # | Step | Owns (paths) | Depends on | Acceptance (test files) | Estimate |
|---|---|---|---|---|---|
| 01 | Integration principals and outreach hook: actor kind `integration` with a scope, `PermIngest`, `IntegrationScope` check, `OutreachScoped` and `OutreachOverride`, migration widening the actor-kind CHECKs | `server/internal/command/`, `server/migrations/`, `server/internal/store/`, `docs/SPEC.md` | `foundation/10` | `server/internal/command/integration_test.go`, `server/internal/command/outreach_test.go`, `server/internal/store/events_test.go` | 0.5 day |
| 02 | Leads: migration, `lead.*` commands, transition table, queries and REST, timeline and search registration, isolation fixtures | `server/internal/lead/`, `server/migrations/`, `server/internal/store/`, `server/internal/app/`, `api/`, `docs/SPEC.md` | `inbound/01`, `crm-core/04`, `crm-core/05`, `crm-core/03` | `server/internal/lead/transition_test.go`, `server/internal/lead/commands_test.go`, `server/internal/lead/queries_test.go`, `server/internal/store/isolation_test.go` | 1 day |
| 03 | Leads inbox UI: list, tabs, filters, keyboard triage, drawer, convert dialog, quick add, empty state, nav badge, 12 locales, Playwright journey | `web/src/features/leads/`, `web/src/app/`, `web/src/api/`, `web/src/i18n/locales/`, `web/e2e/` | `inbound/02`, `crm-core/12` | `web/src/features/leads/Leads.test.tsx`, `web/src/features/leads/ConvertDialog.test.tsx`, `e2e/leads.spec.ts` | 1 day |
| 04 | Capture: `capture_tokens`, `capture_token.*`, `capture.submit`, contact-basis merge, bearer authenticator chain, per-token rate limit | `server/internal/capture/`, `server/internal/httpapi/`, `server/migrations/`, `server/internal/store/`, `server/internal/app/`, `api/`, `docs/SPEC.md` | `inbound/02` | `server/internal/capture/capture_test.go`, `server/internal/capture/basis_test.go`, `server/internal/httpapi/bearer_test.go` | 1 day |
| 05 | Settings › Integrations UI, part 1: capture tokens (create shown once with `curl` example, revoke, last used), settings nav, 12 locales, Playwright journey | `web/src/features/integrations/`, `web/src/app/`, `web/src/api/`, `web/src/i18n/locales/`, `web/e2e/` | `inbound/03`, `inbound/04` | `web/src/features/integrations/CaptureTokens.test.tsx`, `e2e/capture.spec.ts` | 0.5 day |
| 06 | Ingest keys and signing: `ingest_keys`, `ingest_key.*`, `CRM_INGEST_KEY` and HKDF derivation, signature and window verification, `/ingest/v1/events` endpoint with batch results and rate limit | `server/internal/ingest/`, `server/internal/config/`, `server/internal/httpapi/`, `server/migrations/`, `server/internal/store/`, `server/internal/app/`, `api/`, `deploy/`, `docs/SPEC.md` | `inbound/01` | `server/internal/ingest/signature_test.go`, `server/internal/ingest/endpoint_test.go`, `server/internal/config/config_test.go` | 1 day |
| 07 | Ingest processing: `product_users`, `signals`, `ingest.record` (match or create person and organisation, relationship status, signal, lead per product) | `server/internal/ingest/`, `server/migrations/`, `server/internal/store/`, `server/internal/app/`, `docs/SPEC.md` | `inbound/02`, `inbound/06` | `server/internal/ingest/record_test.go`, `server/internal/ingest/duplicate_test.go` | 1 day |
| 08 | PQL rules: pure evaluator, `pql_rules`, `pql_rule.*` with re-evaluation, evaluation in `ingest.record`, queries incl. match preview | `server/internal/pql/`, `server/internal/ingest/`, `server/migrations/`, `server/internal/store/`, `server/internal/app/`, `api/`, `docs/SPEC.md` | `inbound/07` | `server/internal/pql/evaluate_test.go`, `server/internal/pql/commands_test.go` | 1 day |
| 09 | CSV import server: sniffing, header synonyms, pure plan, `import.upload`/`run`/`discard`, preview query, `command.Info.MaxBody` in the REST adapter | `server/internal/csvimport/`, `server/internal/command/`, `server/internal/httpapi/`, `server/migrations/`, `server/internal/store/`, `server/internal/app/`, `api/`, `docs/SPEC.md` | `inbound/02` | `server/internal/csvimport/sniff_test.go`, `server/internal/csvimport/plan_test.go`, `server/internal/csvimport/commands_test.go` | 1 day |
| 10 | Import wizard UI and Integrations part 2 (ingest keys, PQL rule editor), signals in the lead drawer, 12 locales, Playwright journeys | `web/src/features/import/`, `web/src/features/integrations/`, `web/src/features/leads/`, `web/src/app/`, `web/src/api/`, `web/src/i18n/locales/`, `web/e2e/` | `inbound/05`, `inbound/08`, `inbound/09` | `web/src/features/import/ImportWizard.test.tsx`, `web/src/features/integrations/IngestKeys.test.tsx`, `web/src/features/integrations/PqlRules.test.tsx`, `e2e/import.spec.ts`, `e2e/ingest.spec.ts` | 1.5 days |
| 11 | ProspectLists and touches: `prospect_lists`, `prospect_list_members`, `prospect_list.*`, `touch.log` (outreach-scoped), activity types `linkedin`/`sms`, queries | `server/internal/prospect/`, `server/migrations/`, `server/internal/store/`, `server/internal/app/`, `api/`, `docs/SPEC.md` | `inbound/01`, `crm-core/04`, `crm-core/06` | `server/internal/prospect/lists_test.go`, `server/internal/prospect/touch_test.go`, `server/internal/command/outreach_test.go` | 1 day |
| 12 | Lists UI and "Log touch" (lists, person and organisation pages, lead drawer), 12 locales, Playwright journey; smoke steps for capture and ingest | `web/src/features/lists/`, `web/src/features/contacts/`, `web/src/features/leads/`, `web/src/app/`, `web/src/api/`, `web/src/i18n/locales/`, `web/e2e/`, `scripts/smoke.sh` | `inbound/10`, `inbound/11`, `crm-core/12` | `web/src/features/lists/Lists.test.tsx`, `web/src/features/lists/LogTouch.test.tsx`, `e2e/lists.spec.ts` | 1 day |

## Q. Questions for the user

1. **Who are capture tokens and ingest keys?** Options: (a) integration principals built here (a token
   or key that may run only `capture.submit` or `ingest.record`, in one business line), with agents'
   API tokens added on the same mechanism later *(recommended)*, (b) wait for the `agents` proposal and
   make a form backend an agent with a policy.
2. **Who manages capture tokens?** Options: (a) owners and admins (permission `settings`, like ingest
   keys) *(recommended)*, (b) members too, for the lines they can access.
3. **Do capture tokens expire?** Options: (a) only if an expiry is set when creating one; revocable at
   any time, with "last used" shown *(recommended)*, (b) after one year by default, (c) always within 90
   days.
4. **May a capture create deals directly?** Options: (a) yes, when the token was created with "allow
   deals"; leads only otherwise *(recommended)*, (b) always (any pipeline of the token's line),
   (c) leads only in v0.1.
5. **Contact basis of a captured or ingested contact without recorded consent?** Options: (a) `inbound`
   for a new relationship; an existing basis is never weakened and `do_not_contact` never changed
   *(recommended)*, (b) `cold` until a person sets it.
6. **How is the ingest signing secret kept?** HMAC needs the secret itself to verify, so it cannot be
   stored as a one-way hash like tokens. Options: (a) derived from a new server setting
   `CRM_INGEST_KEY` and a stored salt, so the database holds nothing that signs or verifies; rotating
   the setting invalidates all ingest keys *(recommended)*, (b) derived from the existing
   `CRM_SESSION_KEY` (no new setting, but rotating it to sign everyone out also breaks every product's
   ingest), (c) stored encrypted under a server key.
7. **Which lead does a product event go to?** Options: (a) one lead per person and product: later events
   attach to it whatever its status (a disqualified lead shows the new activity; a person can reopen
   it); a new lead only when there is none *(recommended)*, (b) a new lead when the existing one is
   disqualified or converted and a `signup` or `trial_started` arrives.
8. **Organisation of a product user?** Options: (a) only from the event's organisation fields (name,
   domain) *(recommended)*, (b) also from the email's domain, except free-mail providers on a list kept
   as data.
9. **Do `subscribed` and `cancelled` change the relationship?** Options: (a) yes: `subscribed` →
   `customer`, `cancelled` → `former` for the product's line (other statuses untouched, never
   `do_not_contact`) *(recommended)*, (b) no: signals only, a person changes the status.
10. **What does a PQL rule match do?** Options: (a) flags the lead as PQL with the rule's score and
    sorts it first; the status stays for a person or agent to triage *(recommended)*, (b) also moves the
    lead to `qualified`.
11. **Contact basis of imported contacts?** Options: (a) chosen for the whole file in the dry-run step,
    preselected `cold`, with an explanation of what it means for outreach; a mapped column may override
    it per row *(recommended)*, (b) no default: the import cannot run until one is chosen, (c) `cold`
    always, changed afterwards.
12. **When an imported row matches an existing record?** Options: (a) fill only empty fields, by default;
    "skip" and "overwrite" can be chosen per import *(recommended)*, (b) skip by default, (c) overwrite
    by default.
13. **Disqualification reasons?** Options: (a) a fixed list (`not_a_fit`, `no_budget`, `no_response`,
    `competitor`, `duplicate`, `spam`, `other`) plus an optional note, so reports can count them
    *(recommended)*, (b) free text only, (c) a list each workspace edits.
14. **Does logging a touch move a ProspectList member?** Options: (a) yes: a touch for a member who is
    `to_contact` sets `contacted`; other statuses change only by hand *(recommended)*, (b) no: statuses
    change only by hand.

## Q-a. Answers

Wille Faler, 2026-12-14: build all of v0.1.0, proposals "accept with recommendations" (decision
`docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md`). Each question is answered with its recommended option, built, and listed in
`docs/assumptions/inbound.md` for Wille to confirm or change by ticking.
1. (a) integration principals built here (a token or key that may run only `capture.submit` or `ingest.record`, in one business line), with agents' API tokens added on the same mechanism later
2. (a) owners and admins (permission `settings`, like ingest keys)
3. (a) only if an expiry is set when creating one; revocable at any time, with "last used" shown
4. (a) yes, when the token was created with "allow deals"; leads only otherwise
5. (a) `inbound` for a new relationship; an existing basis is never weakened and `do_not_contact` never changed
6. (a) derived from a new server setting `CRM_INGEST_KEY` and a stored salt, so the database holds nothing that signs or verifies; rotating the setting invalidates all ingest keys
7. (a) one lead per person and product: later events attach to it whatever its status (a disqualified lead shows the new activity; a person can reopen it); a new lead only when there is none
8. (a) only from the event's organisation fields (name, domain)
9. (a) yes: `subscribed` → `customer`, `cancelled` → `former` for the product's line (other statuses untouched, never `do_not_contact`)
10. (a) flags the lead as PQL with the rule's score and sorts it first; the status stays for a person or agent to triage
11. (a) chosen for the whole file in the dry-run step, preselected `cold`, with an explanation of what it means for outreach; a mapped column may override it per row
12. (a) fill only empty fields, by default; "skip" and "overwrite" can be chosen per import
13. (a) a fixed list (`not_a_fit`, `no_budget`, `no_response`, `competitor`, `duplicate`, `spam`, `other`) plus an optional note, so reports can count them
14. (a) yes: a touch for a member who is `to_contact` sets `contacted`; other statuses change only by hand

## Built
