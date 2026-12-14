# CRM — Specification (draft)

> Status: **draft for discussion**. Working name: TBD.
> Last updated: 2026-12-14.

## 1. Overview

A CRM for small teams that run **more than one kind of business at once**: e.g. a consultancy that also builds and sells software products. Each business line has its own pipelines, fields and reports, while people and organisations are shared across them.

It borrows from Pipedrive's UX: a pipeline board, activities first, and fast to use. It is **AI-native**: anything a human can do in the UI, an agent can do over MCP or the REST API, under policies enforced by the server. Analysis is done by the user's **own agent** (Claude Code, a cloud agent, or a self-hosted one such as Hermes). The CRM provides the data and the tools, and contains no LLM.

### 1.1 Goals

- Run several business lines (consulting, SaaS products, training, …) in one workspace without mixing their pipelines.
- Support consulting, sales-led SaaS and product-led SaaS sales, both inbound and outbound.
- The UI, API and MCP have the same capabilities: an agent is a first-class user.
- A complete, attributed audit trail of every change, whether a human or an agent made it.
- Multi-tenant and secure enough to sell as a hosted SaaS; simple enough to self-host on one VPS.

### 1.2 Non-goals (for now)

- Marketing automation, landing pages, newsletters.
- Invoicing and accounting.
- A built-in LLM or bundled "AI features". The user brings their own agent.
- Mobile apps (the web UI should still work on a phone).
- Large enterprises (complex territories, hierarchies of hundreds of users).

## 2. Users and tenancy

- **Workspace** is the tenant. All data belongs to exactly one workspace.
- **User** belongs to one or more workspaces through a **Membership** with a role:
  - `owner`: everything, including billing and deleting the workspace.
  - `admin`: settings, business lines, pipelines, custom fields, users, agents.
  - `member`: works with CRM data.
- **Access per business line** (optional): a member can be limited to some business lines. Shared people and organisations stay visible, but deals, leads and relationships in other lines are hidden.
- **Agent** is a principal of its own (see §6), created by an admin, with a role, optional line restrictions and an autonomy policy.
- Hosted: one workspace per subdomain (`acme.<domain>`). Self-hosted: one or more workspaces on one instance.

## 3. Domain model

### 3.1 Structure

| Entity | Notes |
|---|---|
| **BusinessLine** | e.g. "Consulting", "Product X". Has a name, a colour, a default currency, and products (for SaaS lines). |
| **Product** | Belongs to a business line. The unit that product-led signals are attributed to. Has ingest keys (§5.2). |
| **Pipeline** | Belongs to a business line. Has a **motion type** (§4). A line can have several pipelines. |
| **Stage** | Ordered within a pipeline. Has a default win probability and a rotting threshold (days). |

### 3.2 People and organisations (global)

| Entity | Notes |
|---|---|
| **Organisation** | Shared across business lines. Name, domain(s), address, country, size, industry, custom fields. |
| **Person** | Shared across business lines. Name, emails, phones, title, country, linked organisation(s), custom fields. |
| **Relationship** | Links a Person or Organisation to a **BusinessLine**, with its own status for that line (`prospect`, `active`, `customer`, `former`, `partner`, `do_not_contact`), **contact basis** (`cold`, `inbound`, `consent`, `existing_customer`, `referral`; see §6.7), owner, tags and custom fields. A person can be a consulting `customer` and a Product X `prospect` at the same time. |

Deduplication: email (person) and domain (organisation) are unique within a workspace. Creating a record that matches an existing one returns the existing record; a merge command handles the rest.

### 3.3 Selling

| Entity | Notes |
|---|---|
| **Lead** | Comes before any deal, in an inbox per business line. Source (`manual`, `import`, `ingest`, `agent`, `api`), optional target pipeline (used as the default on conversion), status (`new`, `qualified`, `disqualified`, `converted`), linked person/organisation, signals, score (optional, set by a person or an agent). Converting a lead creates a Deal. |
| **Deal** | In a pipeline and stage. Organisation, people (with roles: decision maker, champion, …), owner, status (`open`, `won`, `lost`), lost reason, expected close date, fields for its motion (§4), custom fields. |
| **ProspectList** | Outbound: a named list of people/organisations for a business line, with status per member (`to_contact`, `contacted`, `replied`, `converted`, `excluded`). |

### 3.4 Work

| Entity | Notes |
|---|---|
| **Activity** | `call`, `meeting`, `email`, `task`, `deadline`, or a custom type. Due date/time, assignee, done flag, linked deal/lead/person/organisation. Outbound touches are logged as activities. |
| **Note** | Markdown, linked to any record. Records whether a human or an agent wrote it. |

### 3.5 AI-native records

| Entity | Notes |
|---|---|
| **Event** | Append-only. One per command executed: actor (user or agent), command name, arguments, affected entities, result, timestamp. The audit trail and the raw material for analysis. |
| **Proposal** | A command an agent wanted to run but whose policy requires approval. Holds the command, its arguments, the agent's rationale, and its status (`pending`, `approved`, `rejected`, `expired`). Approving it runs the command as the agent, recording who approved it. |
| **Insight** | Analysis an agent has written: title, Markdown body, scope (workspace, line, pipeline, deal, …), severity, and optionally **suggested commands**. Users accept (running the suggestions, or turning them into proposals) or dismiss. |

### 3.6 Custom fields

- Defined per entity type (Person, Organisation, Relationship, Lead, Deal), and either for the whole workspace or for one business line.
- Typed: `text`, `long_text`, `number`, `money`, `date`, `boolean`, `single_select`, `multi_select`, `url`, `person_ref`, `org_ref`.
- Validated on the server on every write. Each field has a stable key, which is exposed in the API and MCP schemas so agents can see them.

## 4. Pipeline motion types

The motion type decides a deal's fields, how its value is computed, and how it is forecast.

| Motion | Fields specific to the motion | Deal value |
|---|---|---|
| `consulting` | fee type (`fixed`, `time_and_materials`, `retainer`), rate, rate unit (`day`/`hour`), estimated units, retainer months, expected start date | fixed fee, or rate × units, or monthly × months |
| `saas_sales` | product, plan, seats, MRR, contract term (months), trial start/end | ARR (MRR × 12), with the total contract value also shown |
| `generic` | — | amount entered by hand |

Product-led SaaS is not a pipeline type. It arrives as **leads and signals** (§5.2), which can be converted into a `saas_sales` deal when a person needs to step in (e.g. an expansion or enterprise upgrade).

Money: every deal has a currency; each business line has a default currency. In v0.1 reports group by currency and do no FX conversion.

## 5. Inbound, outbound and ingest

### 5.1 Inbound (sales-led)

- Leads are created manually, from CSV import, or through the API/MCP (e.g. an agent processing a contact form or a mailbox).
- **Capture from other apps**: one idempotent API command, `capture`, lets another app (a website's signup form backend, Zapier, a script) do in a single call:
  - match or create the Person and Organisation (by email and domain);
  - create a **Lead** in a business line's inbox, optionally with a target pipeline, **or** create a **Deal** directly in a given pipeline and stage;
  - set custom fields, tags, owner, source and attribution (e.g. UTM parameters, page URL);
  - optionally record consent (wording, timestamp).
  It authenticates with a scoped API token (e.g. allowed only to `capture` into one business line), so it runs from a server, not a browser.
- The leads inbox for each business line is triaged by a person or an agent: qualify → convert to deal, or disqualify with a reason.

### 5.2 Product-led ingest

- Each Product has **ingest keys**. The product's backend sends signed (HMAC) events to `POST /ingest/v1/events`:
  `signup`, `activated`, `usage`, `trial_started`, `trial_ending`, `subscribed`, `cancelled`, plus custom event types.
- Each event carries an external user id, an email, optional organisation/domain information, and properties.
- The CRM matches or creates the Person/Organisation, attaches the signal, and creates or updates a Lead for the product's business line.
- Simple rules turn a lead into a PQL (e.g. "activated and ≥3 seats"). Agents can also score leads.
- Ingest is idempotent (the event id is supplied by the client).

### 5.3 Outbound

- In v0.1: ProspectLists, logged touches (activities), and agents drafting messages that a person then sends from their own email.
- Sending sequences from the CRM is deferred until email sync exists (§11).

## 6. Agents (bring your own)

### 6.1 Principles

- **No LLM inside the CRM.** The server provides data, tools and policies. The agent does the reasoning.
- **Same capabilities as a human.** Every command available in the UI is available over REST and MCP, except a small denylist of admin and security commands (§6.4).
- **Enforced by the server, not by the prompt.** What an agent can do is decided by its policy on the server, whatever the agent was told.

### 6.2 Connecting an agent

- An admin creates an **Agent** in settings (name, description, role, line restrictions, policy).
- Credentials:
  - **OAuth 2.1** for MCP clients that support it (Claude Desktop/Code, hosted agents). The OAuth grant is bound to an Agent principal.
  - **API tokens** (scoped, expiring, revocable) for self-hosted agents and scripts.
- Remote MCP endpoint over Streamable HTTP: `https://<workspace>.<domain>/mcp`.

### 6.3 Autonomy policy

For each agent and each command (with defaults for each command category):

| Policy | Effect |
|---|---|
| `auto` | Runs immediately and is attributed to the agent. |
| `propose` | Creates a Proposal; a person approves or rejects it in the UI. |
| `deny` | Refused, with an error explaining why. |

Suggested defaults: reads, notes, activities, lead creation and enrichment → `auto`; stage moves, value changes, won/lost, conversions, merges → `propose`; deletes → `deny`.

### 6.4 Always denied to agents

Managing users, memberships, agents, policies, credentials, billing, workspace settings and workspace deletion.

### 6.5 Analysis tools

Besides one read tool per entity (with filters), agents get:

- `pipeline_snapshot`: deals by stage, total and weighted values, by line/pipeline/owner.
- `stage_durations`: time spent in each stage, from the event log.
- `conversion_rates`: stage-to-stage and lead-to-deal, over a period.
- `win_loss`: won/lost counts, values and reasons over a period.
- `stale_records`: rotting deals, open deals with no next activity, dormant customer relationships.
- `history`: events for an entity or a period.
- `query`: **read-only SQL over curated views**, run as a restricted database role under the same row-level security, with a statement timeout and a row limit. (D12.)

Agents write their conclusions back as **Insights**, and their intended changes as commands (which run or become Proposals, according to policy).

### 6.6 Example agent jobs (for illustration; run by the user's agent, not by the CRM)

- Triage the lead inbox every morning: enrich, dedupe, qualify or disqualify, propose conversions.
- A weekly pipeline review for each business line, posted as an Insight.
- Find dormant consulting customers and propose reconnect tasks.
- Spot cross-sell: consulting customers who fit a SaaS product's profile.
- Draft outbound messages for a ProspectList.

### 6.7 Outreach rules (by jurisdiction)

Some countries restrict cold outreach (e.g. Germany, Austria and Switzerland forbid cold email to businesses as well as consumers). The CRM enforces this on the server, for **people and agents alike**, on every outreach command.

- **Outreach commands**: in v0.1, drafting outreach, logging an outbound touch, and adding someone to a ProspectList for an email campaign. Later: sending a message, enrolling in a sequence.
- **Rule**: jurisdiction × channel × contact basis → `allow` / `deny`.
  - **Jurisdiction**: the person's country **and** their organisation's country. If they differ, the stricter rule applies. If neither is known, an email domain with a country TLD (e.g. `.de`, `.at`, `.ch`) is used as a hint, again with the stricter rule winning.
  - **Channel**: `email`, `phone`, `linkedin`, `sms`. The default rule set covers email only; rules for other channels can be added.
  - **Contact basis**: from the Relationship (§3.2). `do_not_contact` is always denied on every channel.
- **Denied until verified**: cold outreach to a country is denied until an admin marks that country as verified (an event records who and when). The default rule set denies cold email to DE, AT and CH permanently. Warm contact (`inbound`, `consent`, `existing_customer`, `referral`) is allowed.
- **Enforcement**:
  - **Agents**: a denied command is always refused, whatever the agent's policy, with a reason naming the rule (e.g. `denied: cold email to DE (rule DACH-cold-email)`).
  - **People**: a denied command can be overridden with a written reason, which is recorded in the event log. Only admins can change the rules or mark countries verified.
- **Visible before acting**: read tools and the UI show each contact's outreach eligibility per channel, so agents and people can filter before drafting. Eligibility is also available to analysis and the `query` tool.

## 7. UX (web)

Modelled on Pipedrive:

- **Business line switcher** at the top; the views below it are scoped to the selected line (or "All").
- **Pipeline board**: kanban by stage, drag to move, totals and weighted totals per stage, filters (owner, tag, custom field).
- **Next-activity rule**: open deals without a scheduled activity are flagged; closing an activity prompts for the next one.
- **Rotting**: deals past their stage's threshold are highlighted.
- **Today**: overdue and due activities, pending Proposals, new Insights.
- **Leads inbox** per line, with keyboard triage.
- **Detail pages** for deals, people and organisations: a timeline (activities, notes, events, signals) with relationships across lines visible on people and organisations.
- **Approvals**: queue of agent Proposals with their rationale, a diff, and approve/reject (single or bulk).
- **Insights** feed.
- **Keyboard first**: command palette, quick add, shortcuts.
- **Attribution** is visible everywhere: whether a change came from a person or an agent, and which one.

## 8. Architecture

### 8.1 Shape

```
            ┌──────────── server (hosted, or self-hosted) ──────────────────┐
 Web UI ──┐ │                                                                │
 CLI    ──┼─┼─▶ REST / MCP / ingest ─▶ command layer ─▶ Postgres + events  │
 Agents ──┘ │   (authentication)       (authorisation,                     │
            │                           policy, validation,                  │
            │                           transaction, audit)                  │
            └────────────────────────────────────────────────────────────────┘
```

- **Command layer** (inside the server): every change is a typed command, run in one transaction that also writes its Event. REST, MCP and the UI are adapters over it. Reads go through a parallel query layer.
- **Clients contain no business logic.** The web UI and the (later) CLI are thin clients generated from the API spec.

### 8.2 Stack

- **Go**: server, as one binary (`crmd`): HTTP API, MCP, ingest, background jobs, and the built SPA served from embedded files.
- **TypeScript + React (Vite)**: the web SPA.
- **Postgres**: data, event log, and a job queue (a Go job library on Postgres such as river; no Redis).
- **One source of truth for contracts**: commands and queries are defined once, in Go types with schemas; the OpenAPI spec and the MCP tool schemas are generated from them; the TypeScript client is generated from the OpenAPI spec.

### 8.3 Repository layout (proposed)

```
/server     Go module: cmd/crmd, internal/... (domain, commands, api, mcp, ingest, jobs)
/web        TypeScript SPA
/api        generated OpenAPI spec (checked in, so a change to it shows in review)
/cli        Go module of its own (later): generated client only; cannot import /server
/deploy     Docker Compose, Caddy config, backup scripts
/docs       spec, decisions
```

Features that might become paid (SSO, audit export, hosted billing) stay behind clear package boundaries so that open source, open core or closed remain possible (§12).

### 8.4 Data and consistency

- **Tenant isolation**: shared database, `workspace_id` on every row, Postgres row-level security enforced by setting the workspace per transaction. The application also filters by workspace, but isolation does not depend on it.
- **Optimistic concurrency**: records carry a version; a write against a stale version fails with a conflict (important when people and agents edit at the same time).
- **Idempotency keys** accepted on every command (agents retry).
- **IDs**: UUIDv7.
- **Soft-delete** for user-facing records, with restore; hard delete through a dedicated privacy command (§9).

## 9. Security and privacy

- Passwords hashed with argon2id; invites by link; sessions in HTTP-only cookies. OIDC/SSO later.
- API tokens: shown once, stored hashed, scoped, with expiry and revocation.
- Rate limits per user and per agent.
- Every request authorised in the command layer (role, line access, agent policy).
- Ingest: HMAC signatures, a replay window, a key per product.
- **GDPR**: export a person's data; erase a person. The append-only event log must not keep personal data after erasure: events reference entities by id, and personal data in event payloads is redacted on erasure (D13).
- Agents never get credentials or user secrets through tools.

## 10. Operations

- Self-hosting: `docker compose up` (crmd, Postgres, Caddy for TLS).
- Nightly `pg_dump` backups, with a documented restore.
- Structured logs (JSON), `/healthz`, Prometheus metrics.
- Migrations run on start, forward only.

## 11. Release plan

### v0.1.0: the core

- Workspaces, users, roles, line access, invites.
- Business lines, products, pipelines (`consulting`, `saas_sales`, `generic`), stages.
- People, organisations, relationships per line, dedupe and merge.
- Leads inbox, CSV import, product ingest API, simple PQL rules.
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
- Billing for the hosted product.
- FX conversion in reports.

## 12. Open questions

1. **Licence**: open source, open core, or closed. Undecided; the layout keeps all three possible.
2. **Product name.**

## 13. Decisions so far

| # | Decision |
|---|---|
| D1 | Multi-tenant from day one; small teams; may be sold as hosted SaaS. |
| D2 | People and organisations are global per workspace; status per line lives on Relationship. |
| D3 | The pipeline's motion type decides deal fields and value (consulting, SaaS sales-led, generic); product-led SaaS arrives through ingest. |
| D4 | No LLM in the CRM; bring your own agent via MCP/REST; policy enforced by the server (auto/propose/deny). |
| D5 | All changes go through a server-side command layer that writes an append-only event log. |
| D6 | Clients (web, CLI) are thin and generated from the API spec; server code is never distributed in clients. |
| D7 | Go server, TypeScript/React SPA, Postgres; single binary on a VPS with Docker Compose. |
| D8 | Email/calendar sync after v0.1; outbound in v0.1 is lists, logged touches and agent drafts. |
| D9 | Custom fields are in v0.1, typed, per entity type, for the workspace or one business line. |
| D10 | Billing for the hosted product waits until there is a customer. |
| D11 | CLI after v0.1, as a separate module generated from the API spec. |
| D12 | The `query` tool (read-only SQL over curated views, restricted role, row-level security, timeout, row limit) is in v0.1. |
| D13 | Erasure redacts personal data in event payloads; events reference entities by id. |
| D14 | Won deals stay plain won deals in v0.1; Engagements and Subscriptions come in v0.2. |
| D15 | v0.1 reports group by currency, with no FX conversion. |
| D16 | Lead scoring: simple built-in PQL rules, plus scores set by agents. |
| D17 | Outreach rules by jurisdiction, enforced on the server for people and agents: agents are hard-blocked, people can override with a recorded reason. Cold outreach is denied until a country is verified; DE/AT/CH cold email always denied. Stricter of person and organisation country wins. Default rules cover email only. |
