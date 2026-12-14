# CRM (working name): product and technical specification

The source of truth for behaviour. Read the relevant section before changing behaviour; update it in
the same change. `docs/decisions/` records why each rule exists; D1–D17 below refer to
`docs/decisions/2026-12-14-initial-product-decisions.md`.

Status: draft, agreed with Wille Faler on 2026-12-14. Rules get IDs (`R-<section>.<n>`), each pinned by
a test, as the proposal that builds an area writes them down; until then sections describe intent.

## 0. Purpose

- **Problem:** small teams that run several business lines at once (e.g. a consultancy that also builds
  and sells software products) need one CRM with separate pipelines per line, shared contacts, and
  support for consulting, sales-led and product-led SaaS, inbound and outbound. They want their own AI
  agents to do the work and the analysis, within rules the CRM enforces.
- **Users:** small sales and delivery teams (the first is Wille Faler's consultancy); later, customers of a
  hosted service, who pay for it.
- **Success looks like:**
  - every action available in the UI is available to agents over MCP and REST (checked by a parity test);
  - no outreach is ever recorded that breaks a jurisdiction rule;
  - a lead from a signup form or a product event lands in the right inbox within seconds;
  - the team uses it daily instead of Pipedrive or spreadsheets.
- **Non-goals:**
  - Marketing automation, landing pages, newsletters: other tools do this well; we take their leads in.
  - Invoicing and accounting: out of a CRM's scope.
  - A built-in LLM or bundled "AI features": the user brings their own agent (D4), which keeps hosting
    cheap and data out of third parties' hands.
  - Mobile apps: the web UI works on a phone.
  - Large enterprises (complex territories, hierarchies of hundreds of users): small teams only (D1).

## 1. Glossary

| Term | Meaning |
|---|---|
| **Workspace** | The tenant. All data belongs to exactly one workspace. |
| **User** | A person who logs in; belongs to workspaces through **Memberships**, each with a role. |
| **Business line** | A line of business inside a workspace (e.g. "Consulting", "Product X"), with its own pipelines, leads, fields and reports. |
| **Product** | A SaaS product within a business line; the unit product-led signals are attributed to. |
| **Pipeline** | An ordered set of **Stages** for deals in one business line, with a **motion type**. |
| **Motion type** | `consulting`, `saas_sales` or `generic`: decides a deal's fields and how its value is computed. |
| **Person / Organisation** | A contact or company, shared across the workspace's business lines. |
| **Relationship** | A Person's or Organisation's standing with one business line: status, contact basis, owner, tags. |
| **Contact basis** | Why we may contact someone in a business line: `cold`, `inbound`, `consent`, `existing_customer`, `referral`. |
| **Lead** | A prospect before any deal, in a business line's inbox. A **PQL** is a lead qualified by product signals. |
| **Signal** | A product event (signup, usage, …) attached to a person and lead. |
| **Deal** | An opportunity in a pipeline and stage; `open`, `won` or `lost`. |
| **ProspectList** | A named list of people or organisations for outbound work in one business line. |
| **Activity / Note** | A call, meeting, email, task or deadline / a Markdown note, linked to records. |
| **Command** | A typed change (e.g. `CreateDeal`), run by the server's command layer; every write is one. |
| **Event** | The append-only record of one executed command: actor, command, arguments, result. |
| **Agent** | A non-human principal (an external AI agent) with credentials, a role and an autonomy policy. |
| **Autonomy policy** | Per agent and command: `auto`, `propose` or `deny`. |
| **Proposal** | A command an agent wanted to run that waits for a person's approval. |
| **Insight** | An agent's written analysis, optionally with suggested commands. |
| **Outreach rule** | Jurisdiction × channel × contact basis → allow or deny. |
| **Capture** | The API command other apps call to create a lead or deal (with its person and organisation) in one call. |
| **Ingest** | The signed endpoint products send their events to. |

## 2. Roles and permissions

| Action | owner | admin | member | agent |
|---|---|---|---|---|
| Billing, delete the workspace | ✓ | | | never |
| Users, memberships, roles, line access | ✓ | ✓ | | never |
| Agents, their credentials and policies | ✓ | ✓ | | never |
| Workspace settings, business lines, products, ingest keys, pipelines, stages, custom fields | ✓ | ✓ | | never |
| Outreach rules, mark a country verified | ✓ | ✓ | | never |
| Work with CRM data (people, organisations, leads, deals, activities, notes, lists) in lines they can access | ✓ | ✓ | ✓ | per policy |
| Override a denied outreach command, with a reason | ✓ | ✓ | ✓ | never |
| Approve or reject Proposals, accept or dismiss Insights | ✓ | ✓ | ✓ | never |

- **Access per business line** for members and agents: either **all business lines** (including ones
  created later) or a **chosen set** of one or more. Shared people and organisations stay visible, but
  deals, leads and relationships in other lines are hidden. Owners and admins always have all lines.
- **Invites carry the access:** an invite names the role and the line access (all, or a chosen set); the
  membership created on acceptance gets exactly that. Admins can change a member's access later; every
  change is an event.
- An **Agent** is created by an admin, with a role (as a member), optional line restrictions and an
  autonomy policy (§3.13). The "never" column is the agent denylist.
- The table lives in one place, `server/internal/command/permission.go`, read by the command layer's
  authorisation chain (§3.12).

**Rules** (commands `workspace.rename`, `business_line.create`, `membership.change_role`,
`membership.change_access`, `membership.remove`; package `server/internal/workspace`):

- **R-2.1** Workspace settings and business lines (permission `settings`) and users, memberships, roles
  and line access (`members`) are for owners and admins. Members, and agents whatever their role, are
  refused with `403 forbidden`; a refused command writes nothing.
- **R-2.2** Only an owner gives or takes the owner role. Admins change the other roles. Owners and
  admins always have all lines: making someone an owner or admin sets their access to all lines; a
  member made from an owner or admin keeps all lines until their access is changed (assumed
  2026-12-14, not confirmed; docs/assumptions/foundation.md#a22).
- **R-2.3** A membership's access is all lines (a flag, so it includes lines created later) or a chosen
  set of one or more of the workspace's lines (`membership.change_access`). Only a member's access can
  be narrowed: for owners and admins it is `422 access_fixed_for_role`; a line that is not the
  workspace's is `404 business_line_not_found`.
- **R-2.4** `membership.remove` takes a user out of the workspace: admins remove members and admins,
  only an owner removes an owner. The membership is deleted and the event records it; the user and what
  they did stay (assumed 2026-12-14, not confirmed; docs/assumptions/foundation.md#a20).
- **R-2.5** A workspace always keeps at least one owner: taking the role from, or removing, the last
  owner is `409 last_owner`, also when two owners demote each other at the same moment (membership
  changes in a workspace run one at a time).
- **R-2.6** A member (or agent) with a chosen set of lines never sees a deal, lead or relationship of
  another line, never changes one (a record in a hidden line answers as if it did not exist: `404
  <thing>_not_found`; assumed 2026-12-14, not confirmed; docs/assumptions/foundation.md#a23), and never
  creates one there (`403 business_line_forbidden`). Owners, admins and members with all lines see
  every line, including lines created after they joined. The business-line list shows each reader only
  the lines they may work in.
- Business line names are unique within a workspace, whatever their case (`409
  business_line_name_taken`; assumed 2026-12-14, not confirmed; docs/assumptions/foundation.md#a19).
- Queries (Go, `workspace.Reader`): the current workspace; the members with their role and access,
  readable by every member and agent of the workspace (assumed 2026-12-14, not confirmed;
  docs/assumptions/foundation.md#a21); the business lines the reader may work in. Their REST routes
  come with sign-in (assumed 2026-12-14, not confirmed; docs/assumptions/foundation.md#a24).

## 3. Domain rules

### 3.1 Workspaces and tenancy

- All data belongs to exactly one workspace (D1). A user can belong to several workspaces.
- Hosted: one workspace per subdomain (`acme.<domain>`). Self-hosted: one or more workspaces on one instance.
- **R-3.1.1** Workspaces are created only by the operator: `crmd admin create-workspace --slug <s>
  --name <n> --owner-email <e> [--owner-name <name>]` creates the workspace, the owner's user (unless a
  user with that email exists, who then keeps their name) and the owner membership (all lines) in one
  transaction with one event (`workspace.create`, actor `system`), and prints the owner's one-time link
  to set their password; the link is never stored in the event (assumed 2026-12-14, not confirmed;
  docs/assumptions/foundation.md#a25 for `--owner-name`). A slug that is taken fails with
  `workspace_slug_taken` and writes nothing.

### 3.2 Business lines, products, pipelines, stages

| Entity | Rules |
|---|---|
| **BusinessLine** | Name, colour, default currency, products (for SaaS lines). |
| **Product** | Belongs to a business line. Has ingest keys (§3.10). |
| **Pipeline** | Belongs to a business line; has a motion type (§3.4). A line can have several pipelines. |
| **Stage** | Ordered within a pipeline. Default win probability and a rotting threshold (days). |

### 3.3 People, organisations, relationships

- People and organisations are global per workspace, not per business line (D2).

| Entity | Rules |
|---|---|
| **Organisation** | Name, domain(s), address, country, size, industry, custom fields. |
| **Person** | Name, emails, phones, title, country, linked organisation(s), custom fields. |
| **Relationship** | Links a Person or Organisation to a business line, with its own status for that line (`prospect`, `active`, `customer`, `former`, `partner`, `do_not_contact`), contact basis (§3.14), owner, tags and custom fields. A person can be a consulting `customer` and a Product X `prospect` at once. |

- **Deduplication:** email (person) and domain (organisation) are unique within a workspace. Creating a
  record that matches an existing one returns the existing record; a merge command handles the rest.

### 3.4 Motion types and deal values

The motion type decides a deal's fields, how its value is computed, and how it is forecast (D3).

| Motion | Fields specific to the motion | Deal value |
|---|---|---|
| `consulting` | fee type (`fixed`, `time_and_materials`, `retainer`), rate, rate unit (`day`/`hour`), estimated units, retainer months, expected start date | fixed fee, or rate × units, or monthly × months |
| `saas_sales` | product, plan, seats, MRR, contract term (months), trial start/end | ARR (MRR × 12), with the total contract value also shown |
| `generic` | — | amount entered by hand |

- Product-led SaaS is not a pipeline type: it arrives as leads and signals (§3.10), which can be
  converted into a `saas_sales` deal when a person needs to step in (e.g. an expansion).
- **Money:** every deal has a currency; each business line has a default currency. In v0.1 reports group
  by currency, with no FX conversion (D15).
- Won deals stay plain won deals in v0.1; Engagements and Subscriptions come in v0.2 (D14).

### 3.5 Leads

- A lead comes before any deal, in an inbox per business line.
- Fields: source (`manual`, `import`, `ingest`, `agent`, `api`), optional target pipeline (the default on
  conversion), status (`new`, `qualified`, `disqualified`, `converted`), linked person/organisation,
  signals, score (optional, set by a person or an agent).
- Triage, by a person or an agent: qualify → convert to a deal, or disqualify with a reason.
- Scoring: simple built-in PQL rules (e.g. "activated and ≥3 seats"), plus scores set by agents (D16).

### 3.6 Deals

- In a pipeline and stage. Organisation, people (with roles: decision maker, champion, …), owner, status
  (`open`, `won`, `lost`), lost reason, expected close date, motion fields (§3.4), custom fields.
- **Next-activity rule:** an open deal without a scheduled activity is flagged; closing an activity
  prompts for the next one.
- **Rotting:** a deal past its stage's rotting threshold is flagged.

### 3.7 Activities and notes

| Entity | Rules |
|---|---|
| **Activity** | `call`, `meeting`, `email`, `task`, `deadline`, or a custom type. Due date/time, assignee, done flag, linked deal/lead/person/organisation. Outbound touches are logged as activities. |
| **Note** | Markdown, linked to any record. Records whether a person or an agent wrote it. |

### 3.8 Custom fields

- Defined per entity type (Person, Organisation, Relationship, Lead, Deal), for the whole workspace or one
  business line (D9).
- Typed: `text`, `long_text`, `number`, `money`, `date`, `boolean`, `single_select`, `multi_select`, `url`,
  `person_ref`, `org_ref`.
- Validated on the server on every write. Each field has a stable key, exposed in the API and MCP schemas.

### 3.9 Inbound and capture

- Leads are created manually, from CSV import, or through the API/MCP (e.g. an agent processing a mailbox).
- **Capture:** one idempotent API command, `capture`, lets another app (a signup form's backend, Zapier, a
  script) do in a single call:
  - match or create the Person and Organisation (by email and domain);
  - create a **Lead** in a business line's inbox, optionally with a target pipeline, **or** a **Deal**
    directly in a given pipeline and stage;
  - set custom fields, tags, owner, source and attribution (e.g. UTM parameters, page URL);
  - optionally record consent (wording, timestamp), which sets the contact basis to `consent`.
- Capture authenticates with a scoped API token (e.g. allowed only to `capture` into one business line),
  so it runs from a server, never a browser.

### 3.10 Product-led ingest

- Each Product has **ingest keys**. The product's backend sends HMAC-signed events to
  `POST /ingest/v1/events`: `signup`, `activated`, `usage`, `trial_started`, `trial_ending`, `subscribed`,
  `cancelled`, plus custom event types.
- Each event carries an external user id, an email, optional organisation/domain information, and properties.
- The CRM matches or creates the Person/Organisation, attaches the signal, and creates or updates a Lead
  for the product's business line.
- Idempotent: the client supplies the event id. Signatures are checked within a replay window.

### 3.11 Outbound

- In v0.1: ProspectLists, logged touches (activities), and agents drafting messages that a person sends
  from their own email (D8).
- **ProspectList:** a named list of people/organisations for a business line, with a status per member
  (`to_contact`, `contacted`, `replied`, `converted`, `excluded`).
- Sending sequences from the CRM waits for email sync (§7).
- Every outreach command is subject to the outreach rules (§3.14).

### 3.12 Commands and events

- Every change is a typed command, run by the server's command layer in one transaction that also writes
  its Event (D5). REST, MCP and the UI are adapters over it.
- **Event:** append-only; actor (user or agent, and the approver for an approved Proposal), command name,
  arguments, affected entities, result, timestamp. The audit trail and the raw material for analysis.
- **The command layer** (`server/internal/command`) runs each command as: authorise (a chain of checks:
  the role's permission from §2, with the agent column as a denylist whatever the agent's role; then
  access to every business line the input names; agent policy and outreach rules join the chain later)
  → validate → in one tenant transaction: the idempotency key's stored result if there is one,
  otherwise the handler, then exactly one event (and the key's result) → commit. A refused, invalid or
  failed command writes nothing, no event either. Handlers never write events. crmd itself (operator
  commands, actor kind `system`) holds every permission and every line (assumed 2026-12-14, not
  confirmed; docs/assumptions/foundation.md#a13). Operator commands (`workspace.create`) require the
  permission `operator`, which no role and no agent holds; no adapter exposes them.
- **Event** rows record the actor's kind (`user`, `agent`, `system`) and id, the approver, the command,
  its input (or, for an input holding secrets, what the command declares instead), the affected
  entities (type and id) and the output (or, for an output holding secrets, what the command declares
  instead: the output with its secrets removed; assumed 2026-12-14, not confirmed;
  docs/assumptions/foundation.md#a17).
- **Optimistic concurrency:** records carry a version; a write against a stale version fails with a conflict.
  The caller sends the version it read as `If-Match: "<version>"` (assumed 2026-12-14, not confirmed;
  docs/assumptions/foundation.md#a14); the conflict is `409 version_conflict`.
- **Idempotency keys** are accepted on every command (`Idempotency-Key`, 1–255 printable ASCII
  characters). Within 24 hours, the same actor sending the same key with the same command and input
  gets the first result again (`Idempotent-Replayed: true`) without the command running or a second
  event; for an output holding secrets the replay returns the kept form, never the secret (assumed
  2026-12-14, not confirmed; docs/assumptions/foundation.md#a17); the same key with another input or another command is `409 idempotency_key_reused` (assumed
  2026-12-14, not confirmed; docs/assumptions/foundation.md#a12). Keys belong to the actor. A command
  that failed keeps no result, so its retry runs again (assumed 2026-12-14, not confirmed;
  docs/assumptions/foundation.md#a15). Expired keys are deleted when the workspace stores its next key.
- **Soft-delete** for user-facing records, with restore; hard delete only through the privacy commands (§3.15).

### 3.13 Agents (bring your own)

- **No LLM inside the CRM.** The server provides data, tools and policies; the agent does the reasoning (D4).
- **Same capabilities as a person:** every command in the UI is available over REST and MCP, except the
  agent denylist (§2).
- **Enforced by the server, not by the prompt.**
- **Connecting:** an admin creates an Agent (name, description, role, line restrictions, policy).
  Credentials: OAuth 2.1 for MCP clients that support it (the grant is bound to an Agent principal), and
  API tokens (scoped, expiring, revocable) for self-hosted agents and scripts. Remote MCP over Streamable
  HTTP at `https://<workspace>.<domain>/mcp`.
- **Autonomy policy**, per agent and command, with defaults per command category:

  | Policy | Effect |
  |---|---|
  | `auto` | Runs immediately, attributed to the agent. |
  | `propose` | Creates a Proposal; a person approves or rejects it. |
  | `deny` | Refused, with an error explaining why. |

  Defaults: reads, notes, activities, lead creation and enrichment → `auto`; stage moves, value changes,
  won/lost, conversions, merges → `propose`; deletes → `deny`.
- **Proposal:** the command, its arguments, the agent's rationale, status (`pending`, `approved`,
  `rejected`, `expired`). Approving runs the command as the agent, recording who approved it.
- **Insight:** title, Markdown body, scope (workspace, line, pipeline, deal, …), severity, optional
  suggested commands. Accepting runs the suggestions (or turns them into Proposals); or dismiss.
- **Analysis tools**, besides one read tool per entity (with filters):
  - `pipeline_snapshot`: deals by stage, total and weighted values, by line/pipeline/owner.
  - `stage_durations`: time spent in each stage, from the event log.
  - `conversion_rates`: stage-to-stage and lead-to-deal, over a period.
  - `win_loss`: won/lost counts, values and reasons over a period.
  - `stale_records`: rotting deals, open deals with no next activity, dormant customer relationships.
  - `history`: events for an entity or a period.
  - `query`: read-only SQL over curated views, as a restricted database role under the same row-level
    security, with a statement timeout and a row limit (D12).
- **Stored text is data:** text in the CRM (form fields, notes, signal properties) is returned to agents
  as data and never changes what a caller may do.
- Example agent jobs (run by the user's agent, not by the CRM): triage the lead inbox; a weekly pipeline
  review per business line, posted as an Insight; find dormant consulting customers; spot cross-sell;
  draft outbound messages for a ProspectList.

### 3.14 Outreach rules (by jurisdiction)

Some countries restrict cold outreach (e.g. Germany, Austria and Switzerland forbid cold email to
businesses as well as consumers). The CRM enforces this on the server, for people and agents alike, on
every outreach command (D17).

- **Outreach commands:** in v0.1, drafting outreach, logging an outbound touch, and adding someone to a
  ProspectList for an email campaign. Later: sending a message, enrolling in a sequence.
- **Rule:** jurisdiction × channel × contact basis → `allow` / `deny`.
  - **Jurisdiction:** the person's country and their organisation's country; if they differ, the stricter
    rule applies. If neither is known, an email domain with a country TLD (e.g. `.de`, `.at`, `.ch`) is the
    hint, again with the stricter rule winning.
  - **Channel:** `email`, `phone`, `linkedin`, `sms`. The default rule set covers email only.
  - **Contact basis:** from the Relationship for the command's business line. `do_not_contact` is always
    denied on every channel.
- **Denied until verified:** cold outreach to a country is denied until an admin marks that country as
  verified. The default rule set denies cold email to DE, AT and CH permanently. Warm contact (`inbound`,
  `consent`, `existing_customer`, `referral`) is allowed.
- **Enforcement:** agents are always refused, whatever their policy, with a reason naming the rule (e.g.
  `denied: cold email to DE (rule DACH-cold-email)`). People can override with a written reason, recorded
  in the event.
- **Visible before acting:** read tools and the UI show each contact's outreach eligibility per channel;
  it is also available to analysis and the `query` tool.
- Rules are data (rule sets, verified countries), never code per country.

### 3.15 Privacy

- Export a person's data; erase a person.
- Erasure redacts personal data in event payloads; events reference entities by id (D13).

## 4. Architecture

### 4.1 Shape

```
            ┌──────────── server (hosted, or self-hosted) ──────────────────┐
 Web UI ──┐ │                                                                │
 CLI    ──┼─┼─▶ REST / MCP / ingest ─▶ command layer ─▶ Postgres + events  │
 Agents ──┘ │   (authentication)       (authorisation,                     │
            │                           policy, validation,                  │
            │                           transaction, audit)                  │
            └────────────────────────────────────────────────────────────────┘
```

- Reads go through a query layer parallel to the command layer.
- **Clients contain no business logic** and no server code: the web UI and the CLI are thin clients
  generated from the API spec (D6, D11).

### 4.2 Stack

See `docs/decisions/2026-12-14-working-method-set-up-with-discipline-0-6-0.md` for the criteria.

- **Server:** Go; chi + huma (OpenAPI from code); pgx + sqlc; goose migrations; River (jobs on Postgres);
  the official Go MCP SDK. One binary (`crmd`): HTTP API, MCP, ingest, jobs, the SPA embedded.
- **Web:** React + Vite + strict TypeScript; generated client (openapi-typescript + openapi-fetch);
  TanStack Query; dnd-kit; i18next with ICU messages; Radix primitives.
- **Data:** Postgres (data, event log, job queue); SMTP for invites and password resets.
- **One source of truth for contracts:** commands and queries are defined once in Go; the OpenAPI spec
  and the MCP tool schemas are generated from them; the TypeScript client from the OpenAPI spec. The
  public API is versioned (`/v1`) and changes only compatibly; the gate checks for breaking changes.

### 4.3 Repository layout

```
/server     Go module: cmd/crmd, internal/... (domain, command, query, store, httpapi, mcp, ingest, jobs)
/web        TypeScript SPA
/api        generated OpenAPI spec (committed)
/cli        Go module of its own (v0.2): generated client only; cannot import /server
/deploy     Docker Compose, the CRM's Caddy site block, backup scripts
/docs       spec, decisions, proposals, tasks, assumptions
```

Features that might become paid (SSO, audit export, hosted billing) stay behind clear package boundaries,
so open source, open core or closed all remain possible.

### 4.4 Data

- **Tenant isolation:** shared database, `workspace_id` on every row, Postgres row-level security enforced
  by setting the workspace per transaction. The application also filters by workspace, but isolation
  does not depend on it.
- **Roles:** the migration owner owns the database and every table; the app connects as `crm_app`, which
  is no superuser, has no BYPASSRLS, owns nothing, is no member of a superuser, a BYPASSRLS role or a
  table's owner (it could `SET ROLE` to one), and gets only the privileges each table grants it.
  The deployment creates `crm_app` (LOGIN, with its password) before the first migration; migration 1
  fails when it is missing or exempt from row-level security, and crmd refuses to start when its
  connection is not such a role (assumed 2026-12-14, not confirmed; docs/assumptions/foundation.md#a9).
- **Tenant tables:** `workspace_id uuid not null`; `ENABLE` and `FORCE ROW LEVEL SECURITY` (so the owner
  is held to it too) and the one policy `tenant_isolation` with `USING` and `WITH CHECK` `(workspace_id =
  app_current_workspace())`, all applied by `CALL app_enable_tenant_rls('<table>')`. `app_current_workspace()`
  is the transaction's `app.workspace_id`, or NULL when unset or empty, so without a workspace a tenant
  table shows no rows and takes no writes. `workspaces` itself is keyed by `id`. A tenant table that
  others reference has `UNIQUE (workspace_id, id)`, and foreign keys between tenant tables are composite
  `(workspace_id, <x>_id)`, so a row can never point into another workspace. Every other table is
  declared global (users, the session lookup).
- **One way in:** `store.WithTenant(ctx, workspaceID, fn)` runs `fn` in one transaction with
  `app.workspace_id` set for that transaction only (`SET LOCAL`), committing when `fn` succeeds and
  rolling back otherwise; `store.WithGlobal` runs one without a workspace, for global tables only, and
  sees nothing of tenant tables. A test generated from the catalog checks every tenant table: the standard
  policy, a registered fixture, and that workspace A sees and changes only A's rows and can neither insert
  B's nor move its rows to B.
- **Migrations:** goose SQL files in `server/migrations/`, numbered 1..n without gaps, forward only (no
  Down sections), embedded in crmd. `crmd serve` applies the pending ones as the owner before it
  connects as `crm_app` (several starting at once migrate once: a session lock); `crmd admin migrate`
  does only that. Queries are SQL in `server/internal/store/queries/`, compiled by sqlc (`make gen`).
- **IDs:** UUIDv7, generated in Go; `workspaces.id` is checked to be version 7.
- **Workspaces:** `id`, `slug` (unique, the subdomain: lower-case letters, digits and hyphens, 1-63
  characters, no leading or trailing hyphen), `name` (trimmed, not blank, at most 100 characters),
  `default_locale` (one of the locales of §5.2, held once as the `app_locale` domain, default `en-US`;
  assumed 2026-12-14, not confirmed; docs/assumptions/foundation.md#a10), `created_at`.
  The app role may read, create and update workspaces, not delete them (assumed 2026-12-14, not
  confirmed; docs/assumptions/foundation.md#a11).
- **Users** (global): `id`, `email` (unique, stored lower-cased by Postgres, 3-254 characters), `name`
  (at most 200 characters), `password_hash` (NULL until set), `locale` (one of §5.2, the `app_locale`
  domain, default `en-US`), `created_at`. The app role may read, create and update users.
- **Business lines** (minimal until the CRM core): `workspace_id`, `id`, `name` (trimmed, not blank, at
  most 100 characters, unique per workspace case-insensitively), `version`, `created_at`.
- **Memberships:** `workspace_id`, `id`, `user_id` (one per user and workspace), `role`
  (`owner|admin|member`), `all_lines`, `version`, `created_at`; a CHECK keeps owners and admins on all
  lines. `membership_lines` (`workspace_id`, `membership_id`, `business_line_id`) holds a member's
  chosen set (one to 100 lines; the limits of names and chosen lines are from
  docs/decisions/2026-12-14-workspace-commands-crmd-only-operator-permission-per-workspa.md).
  Workspaces carry a `version` too (`workspace.rename`).
- **Events:** `events` (`workspace_id`, `id` UUIDv7, actor kind and id, `approved_by`, `command`,
  `arguments`, `entities`, `result` as JSON, `occurred_at`) is append-only: the app role may insert and
  read rows, never update or delete them. `idempotency_keys` (`workspace_id`, actor kind and id, `key`,
  `command`, the SHA-256 of command and input, the event, the result and entities, `created_at`,
  `expires_at`): the app role may insert, read and delete them, never update.
- **Money:** integer minor units plus an ISO 4217 code; rates as decimals.

### 4.5 Security

- Passwords hashed with argon2id; invites by link; sessions in HTTP-only cookies. OIDC/SSO later.
- API tokens: shown once, stored hashed, scoped, with expiry and revocation.
- Rate limits per user and per agent.
- Every request authorised in the command layer (role, line access, agent policy, outreach rules).
- Ingest: HMAC signatures, a replay window, a key per product.
- Agents never get credentials or user secrets through tools.

### 4.6 Operations and deployment

- Self-hosting: `docker compose up` (crmd and Postgres).
- **Shared Caddy:** the server may run several apps. One Caddy, in its own Compose project, terminates TLS
  for all of them over a shared external Docker network; the CRM ships its own site block, which that
  Caddy imports, and publishes no ports itself. Workspace subdomains need a wildcard certificate (DNS
  challenge).
- Image published to GHCR; CI (GitHub Actions) runs the same `make check` as developers.
- Nightly `pg_dump` backups, with a documented restore.
- JSON logs (`slog`) and OpenTelemetry traces and metrics to a configurable OTLP endpoint; `/healthz`.
- Migrations run on start, forward only (§4.4).

**The `crmd` binary.** `crmd serve` (the default) migrates the database, then runs the server; it exits
with status 1, after one error log, when the database cannot be migrated or reached; stopped (SIGTERM or
SIGINT) before then, for instance while another instance holds the migration lock, it logs the stop at
info level, flushes telemetry and exits with status 0. `crmd admin
<command>` holds the operator commands: `migrate` applies the pending migrations and prints how many it
applied (it needs only `CRM_DATABASE_OWNER_URL`); `create-workspace` creates a workspace and its first
owner (R-3.1.1; it needs only `CRM_DATABASE_URL` and does not migrate; missing or unknown flags exit
with status 2, a refusal with status 1 and the refusal's code).
`crmd help`.

**Configuration** comes from environment variables only, validated at start; every problem is reported
at once, naming the variable, and the process exits with status 1. Values that hold secrets (passwords
in URLs, the session key) never appear in logs, error messages or the configuration's printed form.

| Variable | Required | Meaning |
|---|---|---|
| `CRM_HTTP_ADDR` | no, `:8080` | listen address (`host:port`) |
| `CRM_DATABASE_URL` | yes | `postgres://` or `postgresql://` URL naming a database, as the app role `crm_app` (§4.4) |
| `CRM_DATABASE_OWNER_URL` | yes | the same database as the migration owner, used only to migrate (assumed 2026-12-14, not confirmed; docs/assumptions/foundation.md#a8) |
| `CRM_BASE_DOMAIN` | one of these two | domain the workspaces are served under, lower case, optional `:port` (hosted mode) |
| `CRM_SINGLE_WORKSPACE` | one of these two | slug of the only workspace: self-hosting mode (decision "Foundation answers", 3); exactly one of `CRM_BASE_DOMAIN` and `CRM_SINGLE_WORKSPACE` is set |
| `CRM_PUBLIC_URL` | with `CRM_SINGLE_WORKSPACE` | `https://` (or `http://` for local use) origin that links in emails point to in self-hosting mode |
| `CRM_SMTP_URL` | no | `smtp://` or `smtps://` URL of the mail server; unset: emails are written to stdout instead (below) |
| `CRM_SESSION_KEY` | yes | at least 32 random bytes, base64 (standard or URL alphabet) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | no | base URL of an OTLP/HTTP collector; unset: nothing is exported |

**Email without SMTP.** When `CRM_SMTP_URL` is unset, crmd warns once at start that email is not
configured, and writes each outgoing email (recipient, subject, body with its links) to stdout as plain
text, never through the structured logger or OTLP, because invite and reset links are secrets. Meant for
development and self-hosting.

**Health.** `GET /healthz`: liveness, `200 ok` while the process serves. `GET /readyz`: `200 ok` when
every dependency is ready, otherwise `503` with a problem body naming it (the database, by a ping).
Readiness is logged only when it changes: a warning once when a dependency becomes not ready (naming
it) and an info line once when all are ready again; repeated probes log nothing. On SIGTERM or SIGINT the server stops accepting connections and lets requests in flight finish,
up to 8 s, then flushes telemetry and exits.

**Observability.** Every request gets a span named after its route (`GET /healthz`), continuing a W3C
`traceparent` sent by the caller; the response carries the trace context in a `Traceparent` header, and
every error body (`application/problem+json`) carries `traceId`. Log lines are JSON on stdout; a line
logged within a request carries `trace_id` and `span_id`. Trace ids exist even with no collector
configured. There is no access log: requests are visible in traces and metrics, and logs are only for
exceptional events. With `OTEL_EXPORTER_OTLP_ENDPOINT`
set, traces, metrics (otelhttp's HTTP server metrics, labelled by route) and logs are exported over
OTLP/HTTP. A panic in a request is logged once at error level and answered `500` with code `internal`.

## 5. Conventions

### 5.1 UX (web)

Modelled on Pipedrive:

- **Business line switcher** at the top; the views below it are scoped to the selected line (or "All").
- **Pipeline board:** kanban by stage, drag to move, totals and weighted totals per stage, filters (owner,
  tag, custom field). Flags for the next-activity rule and rotting (§3.6).
- **Today:** overdue and due activities, pending Proposals, new Insights.
- **Leads inbox** per line, with keyboard triage.
- **Detail pages** for deals, people and organisations: a timeline (activities, notes, events, signals),
  with relationships across lines visible on people and organisations.
- **Approvals:** the queue of agent Proposals with their rationale, a diff, approve/reject (single or bulk).
- **Insights** feed.
- **Keyboard first:** command palette, quick add, shortcuts.
- **Attribution** visible everywhere: whether a change came from a person or an agent, and which one.

### 5.2 Languages and formats

- Locales: en-US (default), en-GB, de-CH, de-DE, fr, es, it, sv, fi, nb, nl, da.
- Dates, numbers and money formatted per locale with `Intl`.

### 5.3 Errors

- HTTP errors as problem+json with a stable code; MCP errors carry the same code and reason (e.g. the
  outreach rule that denied a command).
- **REST shape:** every command is `POST /v1/commands/<name>` (e.g. `/v1/commands/workspace.rename`)
  with its input as the JSON body and its output as the `200` body; queries will be resource-style
  `GET` routes under `/v1`. The OpenAPI document (`api/openapi.yaml`, OpenAPI 3.1) is generated from the
  command registry; each operation names its permission in `x-permission`.
- **Problem body:** `type` (`about:blank`), `title` (the status text), `status`, `code`, `detail` (for
  a person; omitted when there is nothing to say), `traceId`. Statuses and codes:

  | Status | When | Codes |
  |---|---|---|
  | 400 | malformed request | `malformed_json`, `invalid_if_match`, `unreadable_body` |
  | 401 | no valid credentials | `unauthenticated` |
  | 403 | refused by authorisation | `forbidden` (role or agent denylist), `business_line_forbidden` |
  | 404 | a record the input names does not exist | per command (`<thing>_not_found`: `membership_not_found`, `business_line_not_found`, `workspace_not_found`) |
  | 409 | conflict | `version_conflict`, `idempotency_key_reused`, `last_owner`, `business_line_name_taken`, `workspace_slug_taken` |
  | 413 | input over 1 MiB | `body_too_large` |
  | 415 | the body is not sent as JSON (`application/json` or `application/*+json`) | `unsupported_media_type` |
  | 422 | invalid input | `invalid_input` (with `errors: [{location, message}]`, every reason), `invalid_idempotency_key`, per command (`access_fixed_for_role`) |
  | 500 | the server failed | `internal` (no detail; logged once at error level with the trace id) |

  Only 500 is logged at error level; every other status is an expected outcome (CLAUDE.md "Observable,
  with quiet logs"). Invalid input is 422 and a malformed request 400 (assumed 2026-12-14, not
  confirmed; docs/assumptions/foundation.md#a16).

## 6. Quality workflow

The gate, the slow suites and the review loop (see CLAUDE.md and /discipline:working).

## 7. Phases

### v0.1.0: the core

- Workspaces, users, roles, line access, invites.
- Business lines, products, pipelines (`consulting`, `saas_sales`, `generic`), stages.
- People, organisations, relationships per line, dedupe and merge.
- Leads inbox, CSV import, capture API, product ingest API, simple PQL rules.
- Deals, kanban board, next-activity rule, rotting.
- Activities, notes, Today view.
- Custom fields.
- ProspectLists and logged outbound touches.
- Command layer, event log, audit trail.
- Agents: principals, OAuth + API tokens, remote MCP, REST, policies, approval queue, insights, analysis tools.
- Outreach rules by jurisdiction (default: no cold email to DE/AT/CH; unverified countries denied).
- Basic reports: pipeline value and weighted forecast, stage conversion, won/lost.
- Self-host with Docker Compose.

### v0.2

- Thin CLI (generated client).
- Email and calendar sync (Google Workspace, then Microsoft 365).
- Engagements (won consulting work) and Subscriptions (won SaaS), for account history and growth.
- Stripe integration for subscription data.
- Webhooks out (for agents and integrations).

### Later

- Sending outbound sequences (after email sync).
- SSO/OIDC, audit export.
- Billing for the hosted product (waits until there is a customer, D10).
- FX conversion in reports.

### Open questions

In `.agents/STATUS.md`: the licence (open source, open core or closed) and the product name.
