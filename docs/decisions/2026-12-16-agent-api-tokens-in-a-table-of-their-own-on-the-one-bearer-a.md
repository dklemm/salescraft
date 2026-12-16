---
title: Agent API tokens in a table of their own on the one bearer authenticator
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.13", "4.4", "4.5"] # the docs/SPEC.md section(s)
tests: [server/internal/agent/token_test.go, server/internal/httpapi/bearer_test.go, server/internal/app/agents_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/02              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building agents/02. docs/proposals/agents.md §3.2 says: "`api_tokens`: if `inbound` built a table for
its scoped capture tokens, agent tokens are rows of the same table with `agent_id` set and the same
authenticator; otherwise this step creates it *(convention: one bearer-token mechanism, E1)*".
`inbound` built `capture_tokens`, a table shaped for capture: a required `business_line_id`,
`allow_deals`, an optional expiry, and an integration actor scoped to `capture.submit`.

## Decision

- Agents' API tokens live in their own tenant table, `agent_tokens` (migration 23): `agent_id`, `name`,
  `scopes` (`{crm:read}` or `{crm:read,crm:write}`), `token_hash` (SHA-256, unique), `token_hint` (last 4
  characters, as for capture tokens), `created_*`, `expires_at` (required), `revoked_at`,
  `last_used_at`.
- "One bearer-token mechanism" holds at the authenticator: both kinds are `httpapi.Bearer`s on the one
  `httpapi.WithBearers` chain, told apart by prefix (`crmc_`, `crm_at_`), with the same parsing, the
  same 401 for every refusal, the same in-memory token buckets and the same `429 too_many_attempts`.
  Agent tokens are on the chain of the commands (verified with `crm:write`) and on a chain of the
  queries (verified with `crm:read`); capture tokens only on the commands'.
- `agent.NewToken`/`ParseToken` mirror `capture`'s token format (prefix + 43 base64url characters of 256
  random bits, canonical spelling only).

## Alternatives turned down

- **Rows of `capture_tokens` with `agent_id` set:** the table's `business_line_id` would have to become
  nullable, `allow_deals` mean nothing for half the rows, and every query and CHECK would branch on the
  kind; the two kinds also differ in what they authenticate as (an integration scoped to one command vs
  an agent with a policy) and in expiry (optional vs required). Two plain tables are simpler (E1).
- **A generic `api_tokens` table that capture tokens move into:** a migration of `inbound`'s data and
  code outside this task's paths, for no behaviour gained.
- **A shared token helper package for both prefixes:** two short functions each; not worth a package
  boundary yet.
