---
title: 'The query tool can be switched off, for a Postgres without a superuser'
date: 2026-12-20
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Daniel Klemm]       # who decided (names or roles); empty when an agent decided alone
area: [operations, agents/analysis] # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.4, docs/SPEC.md §4.6, docs/SPEC.md R-3.13.10] # the docs/SPEC.md section(s)
tests: [server/internal/store/role_test.go, server/internal/config/config_test.go, server/internal/mcp/mcp_test.go, server/cmd/crmd/main_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: docs/proposals/managed-postgres.md # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Daniel Klemm wanted to run SalesCraft on a Postgres he already has, a Supabase project: "could we use
supabase? I don't want to have another project. I need to keep hosting costs low", and to keep the
change general: "I'd like to keep it opensource (not tied to my deployment)". A managed Postgres gives
no superuser, and migration 28 refuses a database where a superuser has not taken the session
functions from `PUBLIC`
(docs/decisions/2026-12-16-the-query-tool-s-session-functions-are-revoked-by-the-deploy.md). Tried on
Postgres 17 with an administrator like Supabase's (`NOSUPERUSER CREATEDB CREATEROLE BYPASSRLS`):
migrations 1 to 27 applied, 28 failed. He decided to build it in his fork (dklemm/salescraft): "yes,
create the fork and build the setting". Wille Faler, the product owner, has not decided on it.

## Decision

- `CRM_QUERY_TOOL` is `on` (the default, also when unset) or `off`; anything else is a configuration
  error. `crmd serve` and `crmd admin migrate` read it.
- On: nothing changes. Migration 28 refuses an unsafe query role, as the decision of 2026-12-16 says.
- Off: `store.Migrate(..., store.WithoutQueryTool())` sets the session setting `crm.query_tool` to
  `off` on its connections. When migration 28 reads that, its refusal is skipped for the session
  functions the query role may still call, and still raised for a missing or misconfigured role
  (assumed 2026-12-22, not confirmed; docs/assumptions/managed-postgres.md#a3). The server leaves the
  query `query` out: no `GET /v1/analysis/query`, no MCP tool `query`.
- The rest of migration 28 runs either way, and `store.ReadAnalytics` keeps its check before every
  query, so turning the tool on later without a superuser's preparation reads nothing.
- This narrows the decision of 2026-12-16, it does not replace it: that one stays the rule for the
  default.

## Alternatives turned down

- **Detect the missing superuser and switch the tool off by itself:** a deployment whose db-init
  failed would lose the tool silently, where today it fails loudly at the migration.
- **Keep the tool and guard it without a superuser:** no sound way found. A shadowing schema was turned
  down on 2026-12-16; rejecting the functions by parsing the caller's SQL would be a denylist over
  text, which the role exists to avoid.
- **Move the refusal from migration 28 to a check when the server starts:** one mechanism instead of
  two, but it changes what existing tests pin, for nothing the request needs.
- **Keep the route and refuse with a code of its own:** listed for the product owner
  (docs/assumptions/managed-postgres.md#a1); built as absent.

## Conventions taken during the build

- The setting reaches the migration as a session setting set after connecting, not as a startup
  parameter: connection poolers refuse startup parameters they don't know.
- Migration 28 was edited in place (one condition). Goose tracks versions, not contents, so databases
  already migrated are unaffected, and no release has shipped it yet.
- The OpenAPI document keeps describing `query`: it is the API of the default configuration.
