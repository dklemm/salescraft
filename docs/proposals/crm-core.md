---
title: CRM core (lines, pipelines, people, organisations, deals and board, activities, notes, Today, custom fields, audit trail, search)
status: accepted             # proposal | accepted | building | built | dropped
date: 2026-12-14
area: [crm, ux]
decisions: [docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md, docs/decisions/2026-12-14-visual-direction-crisp-and-modern-design-system-light-and-da.md]                # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

Wille Faler, 2026-12-14, after seeing the foundation running: "It's literally empty. ... Please shut it
down, and build the entire scope of the app, using discipline", and "the look-and-feel is a bit
uninspiring. Can we make it more attractive?" He chose "All of v0.1.0" and "Accept with
recommendations" (docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md):
five proposals built in order, each accepted with its recommended answers, every open question built on
the recommendation and listed in `docs/assumptions/crm-core.md` for him to confirm or change by ticking.

This is the second of the five (after `design-system`, before `inbound`, `agents` and `reports`): the
part of the CRM a team works in every day. Its scope, from the decision and docs/SPEC.md §7 "v0.1.0":
business lines (UI and commands), products, pipelines (`consulting`, `saas_sales`, `generic` templates)
and stages; people, organisations, relationships per line, dedupe and merge; deals, the kanban board,
deal values per motion type, the next-activity rule, rotting; activities, notes, the Today view; custom
fields; the audit trail per record; global search; and a demo-data command for local use. Leads,
import, capture, ingest, prospect lists (`inbound`), agent principals, MCP, policy and outreach rules
(`agents`) and reports (`reports`) are not in it; this proposal leaves the hooks they need.

## Summary

- **Catalogue:** business lines get a colour, a default currency and archiving; products; pipelines
  with a motion type, created from a template (`consulting`, `saas_sales`, `generic`) with localised
  stage names; stages with order, win probability and a rotting threshold. Creating a line can create
  its first pipeline in the same command, so a new workspace reaches a usable board in one dialog.
- **Contacts:** people (emails, phones, title, country, organisations) and organisations (domains,
  address, country, size, industry), shared by the workspace (D2); relationships per line (status,
  contact basis, owner, tags, custom fields). Email and domain dedupe on create; merge of people and of
  organisations; soft delete with restore.
- **Deals:** in a pipeline and stage, with organisation, people and roles, owner, status, lost reason,
  expected close, tags and the motion's fields (§3.4). The value is computed on the server from the
  motion (fixed fee, rate × units, retainer, ARR from MRR, hand-entered amount) in integer minor units
  plus ISO 4217 currency, with property tests. A board query gives each stage's deals, counts, totals
  and weighted totals per currency, and the next-activity and rotting flags.
- **Activities and notes:** built-in and custom activity types, due date or time, assignee, done;
  completing an activity can schedule the next one in the same command. Markdown notes with their
  author (person or agent). Today: my overdue and due activities, my deals without a next activity, my
  rotting deals (slots for Proposals and Insights come with `agents`).
- **Custom fields** per entity type, for the workspace or one line, typed (§3.8), with stable keys,
  validated by one pure validator on every write.
- **Audit trail and timeline:** every record's page shows planned activities, then notes, done
  activities and the events that changed it, in readable, localised sentences with who did it (person,
  agent or system). Events learn the business lines they touch, so a restricted member's timeline never
  shows another line's change.
- **Global search** (people, organisations, deals; leads join in `inbound`), typo-tolerant with
  `pg_trgm`, scoped by line access, behind a command palette (Ctrl/Cmd+K) with quick-add actions.
- **Web:** settings (lines, pipelines and stages, products, custom fields, activity types, lost
  reasons), people and organisations (lists and detail), the deal board (drag between stages via
  commands with optimistic concurrency, keyboard accessible) and deal detail, Today as the home
  screen, search; all on the `design-system` components, in 12 locales.
- **`crmd admin seed-demo`** fills a workspace with realistic, fictional demo data through the command
  layer (so events and the audit trail are real), backdated so Today, rotting and the board look lived in.
- Effort: 12 tasks, about 10–12 days of agent build time: 8 server steps, then 4 web steps, the last
  adding the Playwright journeys.

## Assumptions

Each is also a question in §Q; the recommended option is what will be built unless answered otherwise.

- A deal rots when neither a stage change nor a completed activity has touched it for the stage's
  threshold in days (Q1).
- Lost reasons are a list per workspace kept in settings, with an optional comment (Q2).
- Creating a business line offers to create its first pipeline from a template in the same step (Q3).
- Custom fields for one business line exist only on line records (relationships, deals, later leads);
  person and organisation fields are workspace-wide (Q4).
- A merge keeps the survivor's relationship in a line both records had, except that
  `do_not_contact` from either side always wins (Q5).
- Deals are ordered by hand within a board column (drag), new deals at the top (Q6).
- Deal owners and activity assignees are members with access to the record's line; agents are not
  owners in v0.1 (Q7).
- Demo data comes only from `crmd admin seed-demo`, into a workspace without CRM data, with fictional
  names on `.example` domains (Q8).
- Search covers names, emails, phones, domains and deal titles, not note text (Q9).
- A relationship created by hand has contact basis `cold` unless the person chooses another (Q10).
- The weighted value is the deal's value × its stage's win probability; no per-deal override (Q11).

## Purpose fit

Serves the success measure "the team uses it daily instead of Pipedrive or spreadsheets" directly: it is
the day-to-day CRM (board, contacts, activities, Today), modelled on Pipedrive's UX (§5.1) in the
visual direction Wille chose. It also serves "every action available in the UI is available to agents
over MCP and REST": every write here is a registered command and every read a query, so the `agents`
proposal exposes them over MCP without new code per feature (E11). Contact basis on relationships and
person and organisation countries are the data the outreach rules (§3.14, `agents`) decide on. Touches
no non-goal: notes are plain Markdown, no invoicing, no marketing automation, no built-in AI.

## 1. Current state

- Business lines exist only minimally: `server/migrations/00003_members.sql:29-39` (`id`, `name`,
  `version`, `created_at`, case-insensitive unique name, RLS), one command
  `business_line.create` (`server/internal/workspace/commands.go:49-79`, permission `settings`) and the
  query `GET /v1/business-lines` (`server/internal/app/commands.go`, `workspace.Reader.BusinessLines`,
  `server/internal/workspace/queries.go:164`). Line access is enforced: `command.LineScoped` inputs are
  checked by `BusinessLineAccess` (`server/internal/command/checks.go:29`), and line-scoped queries
  filter by `workspace.ScopeOf` (`server/internal/workspace/queries.go:66-80`, "`WHERE (@all_lines OR
  business_line_id = ANY (@lines))`").
- The command layer (`server/internal/command`): `command.Define`, the registry, `*Actor`, idempotency,
  `Tx.ExpectedVersion()` with `If-Match`, one event per command (`server/migrations/00002_events.sql`),
  `EntityRef{Type, ID}` (`server/internal/command/command.go:24`), a clock option used for idempotency
  expiry only (`layer.go:62`).
- Queries: `httpapi.DefineQuery` takes no parameters (`server/internal/httpapi/queries.go:44`): only a
  fixed path and the actor. Lists, detail pages and filters need path ids and query parameters.
- Isolation: `server/internal/store/isolation_test.go` fails for a tenant table without a fixture.
- Web: a small History-API router without path parameters (`web/src/app/router.tsx`), the shell with
  Home (empty) and Members (`web/src/features/shell/Shell.tsx:17-19`), the line switcher
  (`web/src/features/shell/LineSwitcher.tsx`, `selectedLine.tsx`), members screens, 4 catalogue
  namespaces per locale (`web/src/i18n/locales/<locale>/{auth,common,members,shell}.json`), the server's
  own catalogue (`server/internal/i18n/locales/<locale>.json`). The `design-system` proposal brings the
  tokens, the shared components (tables, forms, dialogs, drawers, toasts, empty states, command palette,
  kanban primitives on dnd-kit) and `make e2e`.
- Missing: everything of §3.2–§3.8 beyond line names, the audit-trail view, search, demo data.

## 2. Requirements and sources

- **ISO 4217** currency codes and their minor units (exponent 0, 2, 3 or 4, e.g. JPY 0, EUR 2, BHD 3):
  the SIX "List One" table **(verify)** the current list before step 1; kept as data in the server and
  served to the web, never re-typed in TypeScript (E2).
- **ISO 3166-1 alpha-2** country codes for people and organisations (the outreach rules read them,
  §3.14) **(verify)** the list before step 4; names shown through `Intl.DisplayNames` per locale.
- **Email addresses:** stored trimmed and lower-cased for dedupe (RFC 5321 makes the local part
  case-sensitive in theory, but no mainstream provider treats it so) **(verify)**; parsed with Go's
  `net/mail` and refused when it is no single address.
- **Domains:** lower-cased, `www.` dropped, internationalised domains as their A-label (IDNA 2008, UTS
  #46 via `golang.org/x/net/idna`, already in the module graph) **(verify)**.
- **Postgres `pg_trgm`** is a trusted extension (creatable by a database owner without superuser since
  PostgreSQL 13) **(verify)** with the Postgres 19 image the tests and deployment use and with the
  migration owner's privileges.
- **Reserved demo domains:** `.example` is reserved for documentation (RFC 2606, RFC 6761), so demo
  emails can never reach a real person.
- **Drag and drop accessibility:** dnd-kit's keyboard sensor and live-region announcements (dnd-kit
  docs, "Accessibility") **(verify)**, so the board is usable without a mouse (§5.1 "keyboard accessible").
- **Markdown in notes:** rendered without raw HTML (no `innerHTML`, so the strict CSP of R-4.2.3 holds
  and stored text cannot inject script; §3.13 "stored text is data").
- **Pipedrive's model** as the UX reference (§5.1): stages with probability and rotting, won/lost outside
  the stages, deals ordered in columns, "schedule next activity" after completing one.

## 3. Design

### 3.1 Data model

Every new table is a tenant table: `workspace_id uuid NOT NULL REFERENCES workspaces`, `id` UUIDv7
(checked), `PRIMARY KEY (workspace_id, id)`, `CALL app_enable_tenant_rls('<table>')`, composite foreign
keys `(workspace_id, <x>_id)`, only the grants it needs, a fixture in `isolation_test.go`. Records a
command changes carry `version`; user-facing records carry `created_at`, `created_by_kind` /
`created_by_id` (person, agent or system: attribution, §5.1) and `deleted_at` (soft delete, §3.12).
Owners and assignees reference `memberships (workspace_id, user_id)` with `ON DELETE SET NULL
(owner_id)` *(convention)*, so removing a member (R-2.4) leaves their records unowned instead of failing.

| Migration | Tables (the main columns) |
|---|---|
| `00005_pipelines.sql` | `business_lines` + `colour` (one of the design system's 12 named line colours), `default_currency` (`char(3)`, `^[A-Z]{3}$`, checked against the currency list by the command), `archived_at`. `products` (line, name unique per line case-insensitively, `archived_at`). `pipelines` (line, name, `motion_type` `consulting|saas_sales|generic`, `position`, `archived_at`). `stages` (pipeline, name, `position`, `win_probability` 0–100, `rotting_days` 1–365 or NULL). `lost_reasons` (label, position, archived). `events` + `business_lines uuid[] NOT NULL DEFAULT '{}'` with a GIN index. |
| `00006_custom_fields.sql` | `custom_field_defs` (`entity_type` `person|organisation|relationship|deal|lead`, `business_line_id` NULL = workspace-wide, `key` `^[a-z][a-z0-9_]{0,62}$` unique per entity type, `label`, `type` (§3.8's 11), `options` jsonb (select options with stable keys), `required`, `position`, `archived_at`). |
| `00007_contacts.sql` | `organisations` (name, address parts, `country` char(2), `size` bucket, `industry`, `custom` jsonb, `owner_id`, `merged_into`). `organisation_domains` (unique `(workspace_id, domain)`). `people` (name, title, `country`, `custom`, `owner_id`, `merged_into`). `person_emails` (unique `(workspace_id, email)`, `primary`), `person_phones` (label, number as entered). `person_organisations` (person, organisation, job title, `primary`). `relationships` (line, exactly one of `person_id` / `organisation_id` (CHECK), `status` §3.3's six, `contact_basis` §3.14's five, `owner_id`, `tags text[]`, `custom`; unique per subject and line). |
| `00008_deals.sql` | `deals` (line, pipeline, stage, `motion_type` (copied from the pipeline, CHECK that only its fields are set), `title`, `organisation_id`, `owner_id`, `status` `open|won|lost`, `lost_reason_id` + `lost_comment`, `won_at`/`lost_at`, `expected_close_date`, `currency`, `value_minor bigint` (computed by the command), the motion fields: consulting `fee_type`, `fixed_fee_minor`, `rate_minor`, `rate_unit`, `estimated_units numeric(12,2)`, `monthly_fee_minor`, `retainer_months`, `expected_start`; saas `product_id`, `plan`, `seats`, `mrr_minor`, `term_months`, `trial_start`, `trial_end`; generic `amount_minor`), `tags`, `custom`, `rank` (text, ordering within the column), `stage_entered_at`, `touched_at`). `deal_people` (deal, person, `role` `decision_maker|champion|influencer|user|blocker|other`). `deal_stage_changes` (deal, from and to stage, at, actor: append-only, insert and select only; what `reports` reads for conversion and stage durations instead of parsing event JSON). |
| `00009_activities.sql` | `activity_types` (custom types: key, label, icon; the five built-ins are code, not rows). `activities` (type key, `subject`, `due_date` or `due_at` timestamptz (exactly one), `duration_minutes`, `assignee_id`, `done_at`/`done_by`, links `deal_id`, `person_id`, `organisation_id` (`lead_id` comes with `inbound`), `business_line_id` (the deal's line, NULL when linked only to people and organisations), `body`). `notes` (Markdown `body` ≤ 100 000 characters, author kind and id, the same links and line, `pinned`). Indexes for "next open activity per deal" and "open activities per assignee by due". |
| `00010_search.sql` | `CREATE EXTENSION IF NOT EXISTS pg_trgm`; trigram GIN indexes on people and organisation names, emails, domains and deal titles. |

**Line scoping.** Relationships, deals (and `inbound`'s leads) are line records: queries filter by
`ScopeOf`, and a command naming one in a hidden line answers `404 <thing>_not_found` (R-2.6, #a23). A
command input that names a record rather than a line (e.g. `deal.move` names a deal) loads the record
in the handler and checks `actor.CanAccessLine` there, before any change. Activities and notes take the
line of their deal; one linked only to people or organisations is visible to everyone who sees them.
`EntityRef` gains an optional `BusinessLine`; the layer writes the lines of an event's entities into
`events.business_lines`, and the timeline hides an event naming a line the reader cannot see.

**Soft delete.** `<thing>.delete` sets `deleted_at`; `<thing>.restore` clears it; lists leave deleted
records out unless asked (`deleted=true`), and a deleted record's page says so with a Restore button.
Deleting an organisation or person does not delete their deals; deleting a deal deletes nothing else.
Hard delete stays with the privacy commands (§3.15, later).

### 3.2 Domain logic (pure, property-tested)

- **`server/internal/money`:** the ISO 4217 table (code → minor-unit exponent) as data; `Amount{Minor
  int64; Currency Code}`; `MulRound(minor int64, factor decimal) int64` with half-even rounding and
  overflow refused (`422 amount_out_of_range`); a decimal type for rates and units (string in JSON,
  never float; *(convention)* `github.com/cockroachdb/apd/v3` or a small fixed-point type, chosen in
  step 1 with a decision). Properties: exponent round trips, `MulRound` by 1 is identity, monotonic in
  the factor, never overflows silently.
- **Deal value** (`server/internal/deal/value.go`), per §3.4:
  `consulting/fixed` → `fixed_fee_minor`; `consulting/time_and_materials` → `MulRound(rate_minor,
  estimated_units)`; `consulting/retainer` → `monthly_fee_minor × retainer_months`; `saas_sales` → ARR
  = `mrr_minor × 12`, with TCV = `mrr_minor × term_months` also returned; `generic` → `amount_minor`.
  Weighted = `MulRound(value, win_probability / 100)` (Q11). Missing inputs give value 0 and say which
  are missing (`valueIncomplete: ["estimatedUnits"]`), so a deal can be created before it is priced.
- **Board rank:** fractional string keys between neighbours (`rank.Between(a, b)`), with properties: the
  result sorts strictly between, keys never grow unbounded for repeated inserts at one spot (rebalanced
  within a column when longer than 32 characters).
- **Custom field validator** (`server/internal/customfield`): definition + JSON value → normalised value
  or every reason (text ≤ 1 000, long text ≤ 20 000, number as decimal string, money `{amountMinor,
  currency}`, ISO date, boolean, select option keys that exist and are not archived, URL `http(s)`
  only, `person_ref`/`org_ref` ids that exist and are not deleted). Unknown keys are refused; a field
  of another line or entity type is refused; required fields are required on create. Properties: valid
  values survive a normalise round trip; any mutation of a valid value's type is refused.
- **Flags:** `NextActivityMissing(open deal, open activities)`; `Rotting(deal, stage, lastTouch,
  now)` with `touched_at` = the later of entering the stage and the last completed activity (Q1).
  "Overdue" and "today" are computed in the reader's IANA time zone, which the web sends (`tz`,
  validated against Go's zone database; UTC when absent) *(convention)*.

### 3.3 Commands

All are `command.Define` in their feature package, registered in `app.Commands()`, exposed as `POST
/v1/commands/<name>` (§5.3), taking `If-Match` on every update of a versioned record. The policy
category is what `agents` uses for the autonomy defaults of §3.13 (that proposal owns the field).

| Area (package) | Commands | Permission | Policy category |
|---|---|---|---|
| Lines (`workspace`) | `business_line.create` (+ colour, currency, optional `pipelineTemplate`), `business_line.update`, `business_line.archive`, `business_line.restore` | settings | — (never agents) |
| Catalogue (`pipeline`) | `product.create/update/archive`, `pipeline.create` (`template` `consulting|saas_sales|generic|empty`), `pipeline.update`, `pipeline.archive`, `stage.create`, `stage.update`, `stage.reorder`, `stage.delete` (`moveDealsTo` required when it holds deals), `lost_reason.create/update/archive/reorder`, `activity_type.create/update/archive` | settings | — |
| Custom fields (`customfield`) | `custom_field.create`, `custom_field.update` (label, options, required; never key or type), `custom_field.archive`, `custom_field.reorder` | settings | — |
| Contacts (`contact`) | `organisation.create` (dedupe by domain: returns the existing one with `created: false`), `organisation.update/delete/restore/merge`, `person.create` (dedupe by email), `person.update/delete/restore/merge`, `person.link_organisation`, `person.unlink_organisation`, `relationship.create`, `relationship.update`, `relationship.delete` | data | create/update: enrichment (auto); merge: propose; delete: deny |
| Deals (`deal`) | `deal.create`, `deal.update` (fields and motion fields; recomputes the value), `deal.move` (stage, optional pipeline of the same line and motion, `before`/`after` neighbours for the rank), `deal.win`, `deal.lose` (`lostReasonId`, comment), `deal.reopen`, `deal.delete`, `deal.restore`, `deal.add_person`, `deal.remove_person` | data | create: auto; update: value change (propose); move: stage move (propose); win/lose/reopen: propose; delete: deny |
| Activities and notes (`activity`) | `activity.create`, `activity.update`, `activity.complete` (optional `next` activity, created in the same transaction and event), `activity.reopen`, `activity.delete/restore`, `note.create`, `note.update` (author only), `note.pin`, `note.delete/restore` | data | auto; deletes deny |

Rules the steps write into the spec as R-3.2.x to R-3.8.x and pin with tests, among them:

- A deleted or merged record cannot be changed (`409 <thing>_deleted`); creating a person whose email
  belongs to a deleted person is `409 person_deleted` with its id, so the UI offers Restore.
- `deal.create` needs an open stage of an unarchived pipeline in a line the actor may work in; the
  currency defaults to the line's; a motion field of another motion is `422 invalid_input`.
- `deal.move` to the stage it is in only re-ranks; across pipelines it is refused unless same line and
  motion (`422 pipeline_motion_mismatch`); a stale `If-Match` is `409 version_conflict`. A stage change
  writes `deal_stage_changes` and sets `stage_entered_at`.
- `deal.win`/`deal.lose` set status and time; `deal.lose` needs a lost reason (Q2); a closed deal is
  moved only after `deal.reopen`.
- Owners and assignees must be members with access to the record's line (`422 owner_no_line_access`).
- Update commands answer the record and `changes: [{field, from, to}]`, which the event keeps, so the
  audit trail can say what changed without a second table.
- Merge (`person.merge {survivorId, mergedId, fields}`): one transaction moves emails, phones,
  organisation links, deal people, activities, notes and relationships to the survivor, rewrites
  `person_ref`/`org_ref` custom values, marks the merged record deleted with `merged_into`; per line
  where both had a relationship the survivor's wins, tags are united and `do_not_contact` from either
  side wins (Q5). The event lists every moved id.

### 3.4 Queries

`httpapi.DefineQuery` learns a typed input (path ids and query parameters as a struct with huma tags),
so list and detail routes are defined like commands (step 1). Lists page with an opaque keyset
`cursor` and `limit` (default 50, at most 200) and answer `{<items>, nextCursor}` *(convention)*. All
answers are `Cache-Control: no-store` (personal data) and filter by line scope in SQL.

| Route | Answer |
|---|---|
| `GET /v1/currencies` | ISO 4217 codes with exponent (for the web's money inputs). |
| `GET /v1/business-lines` (extended), `GET /v1/products`, `GET /v1/pipelines?businessLine=` (with stages), `GET /v1/lost-reasons`, `GET /v1/activity-types`, `GET /v1/custom-fields?entityType=` | The settings a screen needs. |
| `GET /v1/people`, `GET /v1/organisations` (`q`, `owner`, `businessLine` + `status` of the relationship, `country`, `deleted`, cursor) and `GET /v1/people/{id}`, `GET /v1/organisations/{id}` | Detail includes emails, phones, organisations or people, relationships in the lines the reader sees, open deals, counts. |
| `GET /v1/deals` (`pipeline`, `stage`, `status`, `owner`, `tag`, `cf.<key>`, cursor) and `GET /v1/deals/{id}` | Deal with value, weighted value, TCV, flags, people, organisation. |
| `GET /v1/pipelines/{id}/board` (`owner`, `tag`, `cf.<key>`, `tz`) | Per stage: count, totals and weighted totals per currency (D15), the first 100 cards in rank order (`stage=<id>&cursor` for more); cards carry next activity (or missing), rotting days. |
| `GET /v1/activities` (`assignee`, `due` `overdue|today|upcoming|done`, `tz`, cursor), `GET /v1/today?tz=` | Today: my overdue and today's activities, my open deals without a next activity, my rotting deals. |
| `GET /v1/timeline?entityType=&entityId=` (cursor) | Planned activities, then notes, done activities and events newest first, each with actor (kind, id, name) and, for events, command, `changes` and entity refs. |
| `GET /v1/search?q=` (1–100 characters) | Up to 5 per kind (people, organisations, deals; leads from `inbound`), ranked by trigram similarity and exact-prefix boosts, line-scoped, deleted records left out. |

### 3.5 Web

Routes (the router learns path parameters, `/deals/:id`, without a new dependency *(convention)*):
`/` Today, `/deals` board (`?pipeline=`, `?view=list`), `/deals/:id`, `/people`, `/people/:id`,
`/organisations`, `/organisations/:id`, `/settings/{lines,pipelines,products,fields,activity-types,lost-reasons}`
(owners and admins), `/members`. All on the `design-system` components; every screen works at phone
width and by keyboard.

- **First run leads somewhere:** an empty workspace's Today shows a short checklist (create a business
  line with a pipeline, add a person, add a deal) with each step's button; an empty board offers "Add
  deal" and, for admins with no pipeline, "Create pipeline from a template". Every list's empty state
  names its first action.
- **Line switcher** shows line colours; the board, lists and Today follow it ("All lines" = every line
  the reader may see).
- **Board:** columns per stage with count, total and weighted total (one line per currency); cards with
  title, organisation, value, owner, a next-activity chip (overdue in the danger colour, today, or a
  warning "No next activity") and a rotting marker. Drag to another stage or within a column runs
  `deal.move` with the card's version (`If-Match`), updates optimistically, and on `409
  version_conflict` puts the card back, refreshes and says so in a toast. While dragging, "Won" and
  "Lost" drop zones appear (Lost opens the reason dialog). Keyboard: focus a card, Space to pick up,
  arrows to move, Space to drop, announced. Filters (owner, tag, custom field), pipeline picker, list
  view as a table.
- **Deal page:** header with title, value (computed, with the motion's inputs in the side panel), stage
  bar (click a stage to move), Won / Lost / Reopen; side panel: organisation, people with roles, owner,
  expected close, motion fields (the form changes with the motion: fee type switches its inputs; ARR and
  TCV shown live from the same rules as the server's), custom fields; main column: composer (Note |
  Activity) and the timeline.
- **People and organisations:** tables with search, filters (line, relationship status, owner,
  country), saved in the URL; detail pages with a relationships panel (one card per visible line:
  status, contact basis, owner, tags, line fields; "Add to line"), organisations or people, deals, and
  the timeline. Creating a person whose email exists shows "Already in the CRM" with a link; "Merge
  with…" opens a side-by-side dialog to choose the survivor and field values.
- **Timeline and composer:** activities due first, then the history; events as sentences ("Anna moved
  the deal from Proposal to Negotiation", "Agent Pipeline-bot changed the value from €12,000 to
  €15,000"), each with an avatar marking person, agent or system. Completing an activity opens "Schedule
  the next one?" with the deal's last type preselected (§3.6), sent as one `activity.complete`.
- **Today:** overdue, today, deals without next activity, rotting deals; check off activities in place.
- **Search and quick add:** Ctrl/Cmd+K opens the palette: results grouped by kind as you type (debounced
  150 ms), Enter opens; actions "New deal / person / organisation / activity" open the quick-add dialogs
  (also on `c` then `d`/`p`/`o`/`a`).
- **Money:** formatted with `Intl.NumberFormat` and the currency's exponent from `/v1/currencies`;
  entered in the person's locale (decimal comma or point) and sent as minor units; parsing and formatting
  are property-tested.
- **Notes** render Markdown without raw HTML *(convention: `react-markdown` without `rehype-raw`,
  checked in step 10 for maintenance and licence, or a small renderer if it fails the check)*.

### 3.6 Localisation

New catalogue namespaces per locale: `deals`, `contacts`, `activities`, `settings`, `today`, `search`,
`timeline` (event sentences per command, ICU with plural and select), in all 12 locales, written for the
market (CLAUDE.md), reviewed by the localisation lens. Pipeline template stage names and the built-in
lost reasons come from the server catalogue in the creating person's locale and become data (renamable).
Dates, numbers, money and countries via `Intl`. Codes in API errors stay English.

### 3.7 Demo data

`crmd admin seed-demo --slug <s> [--seed <n>]` (package `server/internal/demo`, deterministic for a seed):
refuses a workspace that has CRM data, then runs ordinary commands as actor `system` with the layer's
clock set back in time per command, so records, events and the audit trail are real and dated over the
last 120 days. Content: three lines (an EUR consulting line, a USD SaaS product line with two products, a
GBP generic partnerships line), their pipelines from the templates, about 40 organisations in a dozen
countries (including DE, AT, CH, so the outreach rules have cases), 90 people, relationships with mixed
statuses and bases, 50 deals across stages with won and lost history, some rotting, some without a next
activity, activities overdue, today and upcoming, notes, two custom fields per line, all with fictional
names on `.example` domains. `make demo` documents the local-preview flow (create workspace, seed).
Only crmd's operator may set the clock (`command.WithClock` applies to actor `system` only).

### 3.8 Observability

Commands already get a span each; queries get a span `query <id>` with result counts as attributes and a
latency histogram per query id; the board and search queries add a row-count attribute. Search terms,
names and emails never go to logs, spans or metric labels. Expected outcomes (dedupe hits, version
conflicts, not found) are never logged at error level. Seed-demo logs one info line with counts.

### 3.9 Hooks for the later proposals

`inbound` adds `leads` (line-scoped, `lead_id` on activities and notes, lead custom fields, search kind),
and the outreach-checked `touch.log`; `agents` tags these commands with their policy categories (table
in §3.3), exposes them all over MCP from the registry, and adds Proposals and Insights to Today;
`reports` reads `deals`, `stages`, `deal_stage_changes` and `lost_reasons`.

## 4. Options considered

- **Custom field values in EAV rows vs a `custom` jsonb column per record:** jsonb chosen: one read per
  record, GIN-indexable filters, the validator in Go is the single authority on every write; EAV makes
  every list a pivot. Turned down: typed columns per field (DDL at run time, per tenant).
- **Deal value computed in SQL (generated column) vs in Go by the command:** Go chosen, one pure
  function property-tested and shared with the API answer; a generated column would duplicate the
  rules in SQL. The stored `value_minor` lets reports and the board sum without recomputing.
- **Motion fields as typed columns vs jsonb:** typed columns with a CHECK per motion: money stays
  integer minor units enforced by the database (E3, CLAUDE.md "Money").
- **Stage history from the event log only vs a `deal_stage_changes` table:** the table, written in the
  same command, so `reports` and `stage_durations` read rows instead of parsing event JSON; the event
  stays the audit record.
- **Search with Postgres full text (`tsvector`) vs `pg_trgm` vs an external engine:** `pg_trgm`: names
  and emails are short and misspelt, which trigram similarity handles and language stemming does not;
  no new service (S2). Full text over notes can come later (Q9).
- **Board order by a fixed sort vs manual rank:** manual rank (Q6), like Pipedrive and every kanban.
- **Rotting as time in stage vs time without a touch:** time without a touch (Q1).
- **Seeding through SQL fixtures vs through commands:** commands, so the demo exercises the rules,
  writes real events and stays valid as the schema grows; SQL fixtures would bypass the command layer
  (CLAUDE.md "Every change is a command").
- **A routing library (TanStack Router) vs extending the small router:** extending it: a dozen flat
  routes with one id parameter do not justify a dependency (E6); revisit if nested layouts arrive.

Nothing here reopens a recorded decision; it relies on D2, D3, D9, D14, D15 and the foundation's
command, query-route and tenancy decisions.

## 5. Tests and verification

- **Unit and property (Go, rapid):** money (exponents, `MulRound`, overflow), deal value per motion and
  fee type (golden cases from §3.4 plus properties: value ≥ 0, ARR = 12 × MRR, T&M monotonic in units),
  rank keys, custom-field validation per type, rotting and next-activity flags across time zones and
  DST changes, email and domain normalisation (also fuzz, `testing.F`).
- **Real Postgres (testcontainers):** every command's happy path, its refusals and its event; dedupe
  under concurrent creates (two transactions, one person); `deal.move` with a stale version; merge moves
  every row and leaves no dangling reference (property: random graphs of records, merged, then every
  reference resolves to a live record); stage delete with deals; board totals per currency.
- **Cross-tenant isolation:** a fixture per new table in `server/internal/store/isolation_test.go`.
- **Line scoping (property):** a member restricted to some lines never sees a relationship, deal,
  activity, note, event, search hit or board card of another line through any query, and gets `404`
  from any command naming one.
- **API:** every new command and query appears in `api/openapi.yaml`; oasdiff shows no breaking change
  (only additions to `business_line.create` and `GET /v1/business-lines`).
- **Web (Vitest, fast-check):** money parse/format round trip per locale, motion form value equals the
  server's golden cases, board drag and conflict rollback, timeline sentences, settings forms,
  empty states, catalogue parity across 12 locales (existing test).
- **Browser journeys (`make e2e`, Playwright from `design-system`):** on a seeded workspace: create a
  line with a consulting pipeline; add a person and organisation, hit the duplicate hint; create a deal,
  drag it across stages (mouse and keyboard), mark it won and lost with a reason; complete an activity
  and schedule the next; Today shows overdue items; search finds a misspelt name; a restricted member
  sees only their line; dark theme smoke of board and deal page. Failing on console errors.
- **Smoke (`make smoke`):** after the existing steps, `crmd admin seed-demo` in the Compose stack and
  `GET /v1/pipelines/{id}/board` answering cards.

## 6. Build steps

| # | Step | Owns (paths) | Depends on | Acceptance (test files) | Estimate |
|---|---|---|---|---|---|
| 1 | Query groundwork and money: typed query inputs (path ids, query parameters) for `httpapi.DefineQuery`, keyset paging convention; `server/internal/money` (ISO 4217 table with exponents, `Amount`, decimal, half-even `MulRound`); `GET /v1/currencies` | `server/internal/httpapi/`, `server/internal/money/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `foundation/10` | `server/internal/httpapi/queries_test.go`, `server/internal/money/money_test.go`, `server/internal/money/money_property_test.go` | 0.5 day |
| 2 | Lines, products, pipelines, stages: migration 00005; `business_line.update/archive/restore`, colour, currency and template on create; `product.*`, `pipeline.*`, `stage.*`, `lost_reason.*`, localised templates; `EntityRef.BusinessLine` → `events.business_lines`; queries; isolation fixtures | `server/migrations/`, `server/internal/workspace/`, `server/internal/pipeline/`, `server/internal/command/`, `server/internal/i18n/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `crm-core/01` | `server/internal/pipeline/pipeline_test.go`, `server/internal/pipeline/templates_test.go`, `server/internal/workspace/business_line_test.go`, `server/internal/command/event_lines_test.go`, `server/internal/store/isolation_test.go` | 1 day |
| 3 | Custom fields: migration 00006; `server/internal/customfield` validator (all 11 types); `custom_field.*` commands; `GET /v1/custom-fields` | `server/migrations/`, `server/internal/customfield/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `crm-core/02` | `server/internal/customfield/validate_test.go`, `server/internal/customfield/validate_property_test.go`, `server/internal/customfield/commands_test.go`, `server/internal/store/isolation_test.go` | 0.5–1 day |
| 4 | People, organisations, relationships: migration 00007; create with dedupe, update, link, delete/restore; relationships per line; list and detail queries with filters; email/domain/country normalisation | `server/migrations/`, `server/internal/contact/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `crm-core/03` | `server/internal/contact/person_test.go`, `server/internal/contact/organisation_test.go`, `server/internal/contact/relationship_test.go`, `server/internal/contact/normalise_fuzz_test.go`, `server/internal/contact/scope_property_test.go`, `server/internal/store/isolation_test.go` | 1 day |
| 5 | Deals and board: migration 00008; value per motion, rank keys; `deal.*` commands with stage history; deal list/detail and board queries with totals and weighted totals per currency | `server/migrations/`, `server/internal/deal/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `crm-core/04` | `server/internal/deal/value_property_test.go`, `server/internal/deal/rank_property_test.go`, `server/internal/deal/deal_test.go`, `server/internal/deal/board_test.go`, `server/internal/deal/scope_property_test.go`, `server/internal/store/isolation_test.go` | 1 day |
| 6 | Activities, notes, Today, timeline: migration 00009; activity types; `activity.*` (complete with next), `note.*`; next-activity and rotting flags on deals and board; `GET /v1/activities`, `/v1/today`, `/v1/timeline` (line-filtered events, attribution) | `server/migrations/`, `server/internal/activity/`, `server/internal/deal/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `crm-core/05` | `server/internal/activity/activity_test.go`, `server/internal/activity/note_test.go`, `server/internal/activity/today_test.go`, `server/internal/activity/timeline_test.go`, `server/internal/deal/flags_property_test.go`, `server/internal/store/isolation_test.go` | 1 day |
| 7 | Merge and search: `person.merge`, `organisation.merge` (every reference moved, custom refs rewritten, survivor rules); migration 00010 (`pg_trgm`); `GET /v1/search` | `server/migrations/`, `server/internal/contact/`, `server/internal/search/`, `server/internal/store/`, `server/internal/app/`, `api/`, `web/src/api/generated/`, `docs/SPEC.md` | `crm-core/06` | `server/internal/contact/merge_test.go`, `server/internal/contact/merge_property_test.go`, `server/internal/search/search_test.go`, `server/internal/search/scope_property_test.go` | 1 day |
| 8 | Demo data: the layer's clock for handlers and events (actor `system` only); `server/internal/demo` deterministic generator; `crmd admin seed-demo`; `make demo`; seeding in `make smoke` | `server/internal/command/`, `server/internal/demo/`, `server/cmd/crmd/`, `Makefile`, `scripts/smoke.sh`, `.agents/ENVIRONMENT.md`, `docs/SPEC.md` | `crm-core/07` | `server/internal/command/clock_test.go`, `server/internal/demo/demo_test.go`, `server/cmd/crmd/admin_test.go` | 1 day |
| 9 | Web groundwork and settings: path parameters in the router; navigation (Today, Deals, People, Organisations, Settings); line colours in the switcher; shared record pieces (money input and format, custom field inputs and display, owner and record pickers); settings screens (lines with template, pipelines and stage editor, products, custom fields, activity types, lost reasons) | `web/src/app/`, `web/src/features/shell/`, `web/src/features/settings/`, `web/src/features/records/`, `web/src/api/`, `web/src/i18n/locales/` | `crm-core/08`, `design-system/10` | `web/src/app/router.test.tsx`, `web/src/features/records/money.property.test.ts`, `web/src/features/records/CustomFieldInput.test.tsx`, `web/src/features/settings/Pipelines.test.tsx`, `web/src/features/settings/BusinessLines.test.tsx` | 1–1.5 days |
| 10 | People and organisations: lists with search and filters; detail pages with relationships per line, links, deals; the timeline and composer (notes with Markdown, activities, complete and schedule next); create with duplicate hint; merge dialog; delete and restore | `web/src/features/contacts/`, `web/src/features/timeline/`, `web/src/features/records/`, `web/src/i18n/locales/`, `web/package.json`, `web/package-lock.json` | `crm-core/09` | `web/src/features/contacts/People.test.tsx`, `web/src/features/contacts/PersonDetail.test.tsx`, `web/src/features/contacts/Merge.test.tsx`, `web/src/features/timeline/Timeline.test.tsx`, `web/src/features/timeline/Composer.test.tsx` | 1–1.5 days |
| 11 | Deals: the board (drag between stages and within columns by mouse and keyboard, optimistic `deal.move` with `If-Match` and rollback on conflict, won/lost drop zones, totals, flags, filters, list view); the deal page (stage bar, motion form with live value, people and roles, won/lost/reopen, timeline) | `web/src/features/deals/`, `web/src/i18n/locales/` | `crm-core/10` | `web/src/features/deals/Board.test.tsx`, `web/src/features/deals/DealDetail.test.tsx`, `web/src/features/deals/motionValue.property.test.ts`, `web/src/features/deals/LostDialog.test.tsx` | 1–1.5 days |
| 12 | Today, search, quick add and journeys: Today as home with the first-run checklist; the search palette and quick-add shortcuts; Playwright journeys on seeded data (§5) | `web/src/features/today/`, `web/src/features/search/`, `web/src/features/shell/`, `web/src/i18n/locales/`, `web/e2e/crm-core/` | `crm-core/11`, `design-system/12` | `web/src/features/today/Today.test.tsx`, `web/src/features/search/SearchPalette.test.tsx`, `web/e2e/crm-core/board.spec.ts`, `web/e2e/crm-core/contacts.spec.ts`, `web/e2e/crm-core/today-search.spec.ts` | 1 day |

Steps 1–8 share `server/migrations/`, `server/internal/app/` and `api/`, steps 9–12
`web/src/i18n/locales/`, so each runs after the one before. `design-system/03` stands for the step
that delivers the shared components (tables, forms, dialogs, toasts, empty states, command palette,
kanban primitives) and `design-system/05` for the one that adds `make e2e`; adjust both to that
proposal's final numbering when the tasks are created.

## Q. Questions for the user

1. **When does a deal rot?** Options: (a) when nothing has touched it (a stage change or a completed
   activity) for its stage's rotting threshold in days, like Pipedrive *(recommended)*, (b) when it has
   been in its current stage longer than the threshold, whatever happened meanwhile.
2. **Lost reasons:** Options: (a) a list per workspace kept in settings (seeded with "Price", "Timing",
   "Chose a competitor", "No budget", "No response", "Other"), required when marking a deal lost, with an
   optional comment *(recommended: reports can group by it)*, (b) free text only.
3. **Does creating a business line create its first pipeline?** Options: (a) yes, the dialog offers a
   template (consulting, SaaS sales, generic, or none) and creates both in one step *(recommended)*,
   (b) no, pipelines are always created separately.
4. **Custom fields for one business line:** Options: (a) only on records that belong to a line
   (relationships, deals, leads); person and organisation fields are workspace-wide, and line-specific
   facts about a person go on their relationship *(recommended)*, (b) also on people and organisations,
   shown only to people who can see that line.
5. **When merging two people or organisations that both have a relationship with the same line, which
   wins?** Options: (a) the survivor's status, basis and owner; tags united; `do_not_contact` from
   either side always wins *(recommended)*, (b) the person merging chooses per line in the dialog.
6. **How are deals ordered in a board column?** Options: (a) by hand (drag), new deals at the top
   *(recommended)*, (b) a fixed sort (expected close date, then value); dragging only changes stage.
7. **Who can own a deal or be assigned an activity?** Options: (a) members with access to the record's
   line; agents are never owners in v0.1 *(recommended)*, (b) members and agents.
8. **Demo data:** Options: (a) only through `crmd admin seed-demo` into a workspace without CRM data,
   fictional names on reserved `.example` domains *(recommended)*, (b) also a "Load sample data" button
   for new workspaces in the app.
9. **What does global search cover?** Options: (a) names, emails, phones, domains and deal titles
   (leads join with `inbound`), typo-tolerant *(recommended)*, (b) also the text of notes and activities.
10. **Contact basis of a relationship created by hand:** Options: (a) `cold` unless the person chooses
    another, the safe default for the outreach rules *(recommended)*, (b) a required choice every time.
11. **Weighted value of a deal:** Options: (a) value × its stage's win probability *(recommended)*,
    (b) as (a), but a deal may override the probability.

## Q-a. Answers

Wille Faler, 2026-12-14: build all of v0.1.0, proposals "accept with recommendations" (decision
`docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md`). Each question is answered with its recommended option, built, and listed in
`docs/assumptions/crm-core.md` for Wille to confirm or change by ticking.
1. (a) when nothing has touched it (a stage change or a completed activity) for its stage's rotting threshold in days, like Pipedrive
2. (a) a list per workspace kept in settings (seeded with "Price", "Timing", "Chose a competitor", "No budget", "No response", "Other"), required when marking a deal lost, with an optional comment
3. (a) yes, the dialog offers a template (consulting, SaaS sales, generic, or none) and creates both in one step
4. (a) only on records that belong to a line (relationships, deals, leads); person and organisation fields are workspace-wide, and line-specific facts about a person go on their relationship
5. (a) the survivor's status, basis and owner; tags united; `do_not_contact` from either side always wins
6. (a) by hand (drag), new deals at the top
7. (a) members with access to the record's line; agents are never owners in v0.1
8. (a) only through `crmd admin seed-demo` into a workspace without CRM data, fictional names on reserved `.example` domains
9. (a) names, emails, phones, domains and deal titles (leads join with `inbound`), typo-tolerant
10. (a) `cold` unless the person chooses another, the safe default for the outreach rules
11. (a) value × its stage's win probability

## Built
