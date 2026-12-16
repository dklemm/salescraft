---
title: MCP server
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/mcp/, server/internal/app/, server/go.mod, server/go.sum, scripts/smoke.sh, docs/SPEC.md, api/, web/src/api/generated/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/05, agents/08] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/mcp/mcp_test.go, server/internal/mcp/parity_test.go, server/internal/mcp/untrusted_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T14:58:11.874Z'
base: 167fcdb9b4670bc141cbfb9b5cb620397ad1022f
built: '2026-12-16T15:26:42.564Z'
built-tree: 79258610691558649acf5862f52c1722eab15cac
units: [dependencies, infra, server-agents, server-core]
blocked-by:
---

## Brief

Step 9 of the `agents` proposal (docs/proposals/agents.md §6), estimated 1 day:

MCP server: official Go SDK, Streamable HTTP at `/mcp`, tools from registry and queries, per-agent tool list, untrusted-text marking, errors, parity test; smoke addition

The design is in docs/proposals/agents.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/agents.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/agents.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/agents.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `server/internal/mcp/mcp_test.go`
- `server/internal/mcp/parity_test.go`
- `server/internal/mcp/untrusted_test.go`

Plus the tests docs/proposals/agents.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Package `server/internal/mcp`: `catalogue.go` (a tool per exposed command and per query, schemas from
  the OpenAPI document with their components under `$defs`, `Excluded` with reasons), `call.go` (a tool
  call is its REST request served in-process with the agent's own token; answers, proposals, problems
  and refusals as results), `untrusted.go` (the notice and the fenced JSON, backticks escaped),
  `mcp.go` (the SDK's stateless Streamable HTTP handler, bearer authentication, per-agent `tools/list`,
  spans `mcp <method>` / `mcp tool <name>`, `crm_agent_calls_total`). Mounted by `app.mountMCP` at `/mcp`
  inside `MountAPI` (same runner and authenticators as `/v1`). Spec R-3.13.11, §5.3.
- Dependency: `github.com/modelcontextprotocol/go-sdk` v1.9.1 (MIT/Apache-2.0); `github.com/google/jsonschema-go`
  v0.4.3 (MIT, already the SDK's) used directly by the tests. govulncheck clean.
- Decision: docs/decisions/2026-12-16-the-mcp-adapter-runs-each-tool-call-as-its-rest-request-insi.md.
- Assumptions (spec markers agents.md#a67 to #a70): command tools take the input's fields at the top
  level plus `idempotencyKey`, `ifMatch`, `rationale` (a67); each MCP request counts in a per-agent bucket
  at the read rate besides REST's (a68); error results carry the problem as text only, `retryAfter`,
  locations under `arguments` (a69); the token's scope does not narrow the tool list (a70).
- Tests: `server/internal/mcp/mcp_test.go` (tools/list per agent and after a policy change, a call per
  kind against real Postgres with output-schema conformance, invalid arguments, authentication, spans and
  metric), `parity_test.go` (every contract operation a tool or excluded; schemas equal to the committed
  contract's; the §2 denylist is exactly what no agent lists), `untrusted_test.go` (rapid: no stored text
  leaves the fence and the JSON reads back; stored injections change neither the tool list nor what the
  agent may do), `call_test.go` (request translation and failure answers with a stand-in REST).
  `scripts/smoke.sh`: an agent and its token, `tools/list` and `business_lines_list` over `/mcp`.
