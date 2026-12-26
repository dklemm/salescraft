# SalesCraft

**An open-source CRM for small teams that run several businesses at once, where your own AI agents
work beside you under rules the server enforces.**

Consultancies that also sell software, studios with a product on the side, agencies with a partner
programme: one team, several business lines, each with its own pipeline, its own way of valuing a deal
and its own leads, sharing one address book. Everything a person can do in the app, your agents can do
too, over MCP and a REST API, with you deciding which changes they make on their own and which wait
for your approval. SalesCraft calls no AI model itself: you bring the agent (Claude Code, a cloud agent,
your own script), and your data stays on your server.

It runs on one small server: one Go binary with the web app built in, and Postgres. MIT licensed.

![The deals board: a pipeline's deals by stage, with values, weighted values and next steps](docs/screenshots/board.png)

## What it does

**Several business lines, one team.** Each line has its own pipelines, stages, products, custom
fields and currency; people and organisations are shared, with a relationship status per line
("Consulting: customer", "Software: prospect"). Members can be limited to the lines they work in.

**Deals the way each business sells.** Pipelines come from three templates, each valuing a deal its
own way: consulting (fixed fee, time and materials or retainer), sales-led SaaS (product, plan, seats,
MRR, ARR and contract value) and a generic one. Drag deals across the board, see weighted values and
stage probabilities, and spot deals with no next step or that have sat idle too long.

**Today, activities and notes.** Calls, meetings, emails, tasks and deadlines, with what is overdue,
what is due today and which deals need a next step on one page. Every record has its timeline and its
audit trail.

**Leads from everywhere.** A leads inbox per line, fed by hand, by CSV import (with a preview and
duplicate matching), by your website's forms through a capture API, and by your product: send it
signup and usage events and simple rules mark product-qualified leads. Prospect lists and logged
outreach for outbound.

**Your agents, under your rules.** Create an agent, give it a token or connect an MCP client over
OAuth, and choose per command whether it acts on its own, proposes the change for a person to approve,
or is refused. Proposals wait in an approvals queue with the agent's reasoning and exactly what would
change. Agents also get read-only SQL over safe views for analysis, and can file insights for the
team. Text stored in the CRM is handed to agents marked as data, never as instructions.

**Outreach rules by country.** Who may be contacted, on which channel and on which basis (consent,
existing customer, cold) is checked on the server for people and agents alike. Built-in rules: no
contact on a business line where someone's status is do-not-contact, no cold email to Germany, Austria and Switzerland, and no
cold email to a country until an admin has checked its rules. Your workspace can add stricter ones.
They are a safety net, not legal advice.

**Reports.** Pipeline value and weighted value by stage, owner or line; a forecast of won and expected
revenue by month; won and lost deals with their reasons and sales cycle; stage-to-stage conversion.
Every chart can be read as a table.

**For everyone on the team.** Light and dark themes, a command palette and keyboard shortcuts, screens
that work on a phone, accessible to keyboard and screen-reader users, and in twelve languages: English
(US and UK), German (Germany and Switzerland), French, Spanish, Italian, Dutch, Swedish, Danish,
Norwegian and Finnish.

**Sign in with your identity provider.** Each workspace signs in either with passwords or with one
OpenID Connect provider, and then the provider decides who gets in: people join on their first sign-in
with a verified email address, optionally only from your domains, and get the business lines you choose
for newcomers (none by default) until an admin gives them more. Removing someone in the CRM keeps them
out even while the provider still lets them in. Tested with Keycloak; Microsoft Entra ID works through its
`xms_edov` claim but is not yet tried: [deploy/README.md](deploy/README.md), "Sign in with an OIDC
provider".

**One server, several teams.** One instance can serve one workspace at your own address, or many
workspaces on subdomains, each isolated by Postgres row-level security.

## Screenshots

| | |
|---|---|
| ![Today: overdue and due activities, and deals without a next step](docs/screenshots/today.png) | ![A deal with its value, details, planned activities and history](docs/screenshots/deal.png) |
| **Today**: what is overdue, what is due and which deals need a next step | **A deal**: its value, stage, next steps and history |
| ![The approvals queue with an agent's proposal and what it would change](docs/screenshots/approvals.png) | ![An agent's policy: per command, Auto, Propose or Deny](docs/screenshots/agent.png) |
| **Approvals**: an agent proposes, a person decides | **Agent policy**: per command, Auto, Propose or Deny |
| ![The pipeline report: open deals by stage](docs/screenshots/reports-pipeline.png) | ![The forecast report: won and expected by month](docs/screenshots/reports-forecast.png) |
| **Pipeline report** | **Forecast** |
| ![The leads inbox](docs/screenshots/leads.png) | ![People across all business lines](docs/screenshots/people.png) |
| **Leads inbox** | **People** across business lines |
| ![Outreach rules: built-in rules and verified countries](docs/screenshots/outreach.png) | ![The deals board in the dark theme](docs/screenshots/board-dark.png) |
| **Outreach rules** | **Dark theme** |

All names and figures in the screenshots are the fictional demo data that `scripts/try.sh` loads.

## Try it on your machine

You need Docker (with Compose), git, openssl and curl.

```sh
git clone <this repository> crm && cd crm
scripts/try.sh
```

The script builds the image, starts Postgres and SalesCraft on <http://localhost:8080>, creates a
workspace filled with four months of fictional demo data (three business lines, 40 organisations,
90 people, deals, activities and notes) and prints a one-time link to set the owner's password. Sign in
as `owner@demo.example`.

- Another port: `CRM_TRY_PORT=8090 scripts/try.sh`.
- A published image instead of building one: `CRM_IMAGE=ghcr.io/<owner>/<repository>:<version>
  scripts/try.sh` (see [Releases](#releases)).
- No mail server is set up, so invitation and password-reset emails are printed in the log:
  `scripts/compose.sh -p crm-try logs crmd`.
- Stop it and delete everything: `scripts/try.sh down`.

It is for trying SalesCraft out only: throwaway secrets, plain HTTP and no backups.

## Run it for your team

[deploy/README.md](deploy/README.md) is the full guide. In short, on a server with Docker:

1. Put a reverse proxy with TLS in front of it. The guide sets up Caddy, shared with any other apps on
   the server.
2. Copy `deploy/.env.example` to `deploy/.env`, make it readable only by you (`chmod 600
   deploy/.env`) and fill it in: the image, passwords, a session key, your address and your mail
   server.
3. `docker compose -f deploy/compose.yml up -d`. SalesCraft creates its database and migrates it on start.
4. Create your workspace and its first owner:
   `docker compose -f deploy/compose.yml exec crmd /crmd admin create-workspace --slug acme --name
   "Acme Ltd" --owner-email you@acme.example`. It prints a one-time link to set your password; then
   invite your team from the Members page.
5. Schedule `scripts/backup.sh` nightly and copy the dumps off the server. `scripts/restore.sh`
   restores one.

There is no sign-up page: workspaces are created only by whoever runs the server, with the command in
step 4.

Already have a managed Postgres (Supabase, RDS and the like)? SalesCraft can use a database on it instead
of its own Postgres, without the agents' SQL tool: [deploy/README.md](deploy/README.md), "On a managed
Postgres".

## Connect an agent

In the app, open **Settings › Agents**, create an agent and choose its business lines and policy.
Then either:

- **create an API token** for it: the app shows the command to add SalesCraft to Claude Code as an MCP
  server, `claude mcp add --transport http crm https://<your address>/mcp --header "Authorization:
  Bearer <token>"`; or
- **connect an MCP client that supports OAuth** (such as Claude) to `https://<your address>/mcp`: an
  owner or admin approves it in the browser and picks the agent it acts as.

Every MCP tool is a command or query of SalesCraft, with the same permissions, policies, outreach rules
and rate limits as the REST API (`/v1/...`, described in [api/openapi.yaml](api/openapi.yaml)).

## Releases

Each version tag publishes the image to the GitHub Container Registry,
`ghcr.io/<owner>/<repository>:<version>`, for Intel and ARM servers, once every check has passed on
the tagged commit ([.github/workflows/release.yml](.github/workflows/release.yml)). Set it as
`CRM_IMAGE` in `deploy/.env`; to update, change the version and run `docker compose -f
deploy/compose.yml up -d` again. Until the first release, build the image yourself with `make image`.

## Status

Version 0.1: everything above is built and tested. Email and calendar sync, a command-line client
and webhooks are planned. The product's full specification is
[docs/SPEC.md](docs/SPEC.md), and the reasons behind its decisions are in
[docs/decisions/](docs/decisions/).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem, see [SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE), © 2026 Chaordic GmbH. The Inter typeface the app ships with is under the SIL Open Font
License.
