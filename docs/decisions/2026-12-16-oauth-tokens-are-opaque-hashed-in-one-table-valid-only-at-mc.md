---
title: 'OAuth tokens are opaque, hashed, in one table, valid only at /mcp, on the agents'' shared bearer'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents]               # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-3.13.15, docs/SPEC.md §4.5]
tests: [server/internal/oauth/flow_test.go, server/internal/app/oauth_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/10              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building agents/10 (OAuth 2.1 for MCP clients): the proposal (docs/proposals/agents.md §3.4) asks for
opaque access tokens (`crm_oa_…`, 1 hour) and rotated refresh tokens, stored hashed, with the audience the
workspace's `/mcp`. How to store and check them was left to the build.

## Decision

- Access and refresh tokens live in one tenant table, `oauth_tokens` (`kind` access|refresh, the SHA-256
  of the token, the grant, the resource, `expires_at`, `used_at`, `revoked_at`); codes in `oauth_codes`.
  A token is 32 random bytes, base64url, behind its prefix (`crm_oa_`, `crm_or_`, `crm_oc_`); only the
  canonical spelling parses (`oauth.ParseSecret`).
- crmd's agent bearer (`app.agentTokens`) takes every `crm_` token and sends `crm_at_` to the API-token
  authenticator and `crm_oa_` to `oauth.Authenticator`, so an agent has one set of rate buckets whichever
  credential it uses (R-3.13.6).
- The resource is checked by the authenticator: `/mcp` is wrapped in `oauth.AtResource`, which puts the
  expected resource in the request's context; anywhere else (REST), an OAuth access token does not verify.
- An access token is checked against its agent as the agent is now (active, its lines and policy are read
  on each request), like an API token; revoking the grant revokes its tokens in the same statement.
- Refreshing runs in one transaction outside the command layer and writes no event (as the proposal says:
  "refreshing slides like a session and writes no event"); issuing for a code and revoking are commands
  run as the agent (`oauth.token_issue`, `oauth.token_revoke`) on a layer of the OAuth server's own, as are
  registration and storing a request (`oauth_client.register`, `oauth_request.create`, as the system).
  None of these has a REST route: they need `agent_auth` or `operator`.

## Alternatives turned down

- JWT access tokens: no revocation without a deny list, and key management; the lookup per request is the
  same as a session's or an API token's.
- A table per token kind: the same columns and the same lookups twice.
- A second bearer for OAuth tokens: two rate buckets per agent, so an agent could double its rate by
  using both kinds of credential.
- Checking the audience in the MCP package: it knows nothing of OAuth; the resource is the URL crmd
  serves it at, which the app layer knows.
- Refresh as a command with its event: an event every hour per connected client, recording nothing a
  person needs; the proposal rules it out.
