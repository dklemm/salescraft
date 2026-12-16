---
title: 'The MCP adapter runs each tool call as its REST request inside crmd, with the official Go SDK, stateless'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents/architecture]  # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-3.13.11]                     # the docs/SPEC.md section(s)
tests: [server/internal/mcp/parity_test.go, server/internal/mcp/mcp_test.go, server/internal/mcp/call_test.go, server/internal/mcp/untrusted_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/09              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task agents/09 (docs/proposals/agents.md §3.5): a remote MCP server at `/mcp`, one tool per command and
query, "the input and output schema huma derives for OpenAPI (one schema source)", calls "through the
same `command.Layer.Run` and query functions as REST", and a parity test (E11). The task owns
`server/internal/mcp/` and `server/internal/app/`, not `server/internal/httpapi/`, where a query's run
function, its input and output types and all of the request decoding and validation are unexported.

## Decision

- **Official SDK:** `github.com/modelcontextprotocol/go-sdk` v1.9.1 (MIT/Apache-2.0, maintained by the
  MCP project with Google), its low-level `Server.AddTool` (we validate, not the SDK) and
  `StreamableHTTPHandler` with `Stateless: true` and `JSONResponse: true`: each request carries its bearer
  token and stands alone, so no session ties a client to one crmd process, and answers are plain JSON.
  The SDK passes the HTTP request's context to the handlers (checked by the tests for every protocol
  version it speaks), which is how the authenticated agent reaches them. Its DNS-rebinding protection is
  off: it is for MCP servers on a person's machine; this one serves every workspace's host and takes only
  bearer tokens. What the SDK logs at error level is written as a warning (it cannot tell a client's
  mistake from a failure; our own failures are logged by us).
- **Calls go through REST in-process:** `app.mountMCP` mounts the command and query routes a second time
  on a router of their own, with the same runner (the policy layer of `app.NewLayer`) and the same
  authenticators as `/v1`, so the same per-agent rate-limit buckets; a tool call builds the REST request
  of its command (`POST /v1/commands/<name>`, input as body, `idempotencyKey`/`ifMatch`/`rationale` as the
  headers) or query (`GET /v1/<path>`), presents the agent's own `Authorization`, serves it on that router
  with a fresh route context, and turns the answer into the result (200/202 as structured content, a
  problem as an error result). Authentication, scopes, rate limits, policy, outreach rules, validation,
  error codes and error logging are REST's by construction, which is what E11 asks.
- **Schemas from the OpenAPI document:** the tools' schemas are read from the document `httpapi.Spec`
  makes of the same registry and queries (what `make gen` commits), each tool's reachable components
  copied under `$defs` with their references made local. The parity test builds the tools from the
  committed `api/openapi.yaml` and from the live registry and requires the same schemas.

## Alternatives turned down

- **Run commands with `command.Layer.Run` and queries through their functions directly from package
  `mcp`:** needs `httpapi.Query`'s run function and types exported and the body/parameter decoding and
  validation either exported or copied (a second validator would drift: E2). Outside this task's paths;
  worth revisiting if the in-process request shows up in profiles, by exporting those from `httpapi`.
- **One `mcp.Server` per request with only the agent's tools:** registering ~170 tools per request; a
  receiving middleware answers `tools/list` from the agent's actor instead.
- **Schemas by a second huma registry in package `mcp`:** would have to repeat `httpapi`'s type aliases
  (uuid, decimal, currency code), a second schema source.
- **Stateful sessions (SSE, `Mcp-Session-Id`):** ties a client to one process and keeps per-session state
  for nothing the tools need; the proposal asked for stateless.
- **The SDK's `auth.RequireBearerToken`:** answers in plain text and knows no rate limits; the endpoint
  uses httpapi's bearer authenticator and problem answers like REST.

## Conventions taken during the build

- Tool calls are counted in `crm_agent_calls_total{tool_or_command, outcome}` with `ok`, `proposed`,
  `refused`, `failed`; the label is the command's or query's name (from code, a bounded set).
- The maximum MCP request body is the largest command body limit plus 64 KiB for the JSON-RPC around it.
