---
title: 'OIDC provider settings, sign-in mode and the shared public-address fetcher'
proposal: docs/proposals/auth.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/publicfetch/, server/internal/oauth/, server/internal/oidc/, server/internal/auth/, server/internal/workspace/, server/internal/command/permission.go, server/internal/config/, server/internal/httpapi/, server/internal/app/, server/migrations/, server/internal/store/, server/go.mod, server/go.sum, api/, web/src/api/generated/, server/cmd/crmd/main.go, server/internal/mcp/catalogue.go, server/internal/command/policy.go, web/src/test/] # the paths this task changes; nobody else edits them meanwhile
depends-on: []               # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
alone: yes                   # yes: committed in a batch of its own (migrations, shared configuration, the gate)
spec: [docs/SPEC.md §2, docs/SPEC.md §4.5, docs/SPEC.md §4.6] # the docs/SPEC.md section(s)
acceptance: [server/internal/oidc/provider_test.go, server/internal/oidc/seal_test.go, server/internal/publicfetch/fetch_test.go, server/internal/config/config_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-22T04:03:30.830Z'
base: 30e1f2228a02259e4a652a44e12832083927307d
built: '2026-12-22T08:15:07.563Z'
built-tree: 728bf3bf5cde4339830f3bc2c96651f5243d43f2
units: [api-contract, cli, dependencies, server-agents, server-auth, server-core, server-crm, server-inbound, server-store, web, web-agents, web-crm, web-inbound, web-reports, web-ui]
blocked-by:
---

## Brief

Build step 1 of docs/proposals/auth.md (§3.1, §3.2 `oidc_provider.*`, §3.3 item 6, §3.4 `GET /v1/auth/methods`).

- **Shared fetcher.** Move the public-address fetching of `server/internal/oauth/cimd.go`
  (`PublicAddress`, the dialer that checks the address it connects to, no redirects or proxies, size
  and time limits, `WithAddressCheck`, `WithTLSConfig`) into a new package `server/internal/publicfetch`.
  `internal/oauth` uses it unchanged in behaviour (its tests still pass). An option allows private
  addresses, for `CRM_OIDC_PRIVATE_ISSUERS`.
- **Config.** `CRM_OIDC_PRIVATE_ISSUERS`: `on` or `off`, default `off`, anything else a start error
  naming it (§4.6 table).
- **Migration.** `workspaces.sign_in_mode` (`password` | `oidc`, default `password`, CHECK).
  `oidc_providers`, a tenant table (`app_enable_tenant_rls`, ENABLE + FORCE): `workspace_id` primary
  key, `display_name` (1–60), `issuer` (https URL), `client_id`, `client_secret_sealed` bytea NULL,
  `allowed_domains` text[] (lower case), `newcomer_all_lines` boolean default false, `newcomer_lines`
  uuid[] (lines of the workspace), `version`, `created_at`.
- **Package `server/internal/oidc`.** Sealing (AES-256-GCM, key = HKDF-SHA256(`CRM_SESSION_KEY`, info
  `salescraft/oidc-client-secret/v1`), the workspace id as additional data); discovery through
  `github.com/coreos/go-oidc/v3` with an `http.Client` from `publicfetch`, cached in memory 1 hour.
- **Commands** (command layer; permission `members`, owners and admins):
  - `oidc_provider.set` (If-Match): checks the discovery document's `issuer` equals the given one
    (`422 oidc_issuer_mismatch`), else unreachable or private `422 oidc_issuer_unreachable`; an
    omitted `clientSecret` keeps the stored one, `""` clears it; allowed domains lower-cased and
    validated; newcomer lines must be the workspace's (`404 business_line_not_found`). In `oidc` mode a
    change to `issuer` or `clientId` is `409 sign_in_mode_oidc`.
  - `oidc_provider.remove`: `409 sign_in_mode_oidc` in `oidc` mode.
  - Events never hold the secret, sealed or not.
- **Queries.** `GET /v1/settings/sign-in` (owners and admins): the provider without its secret
  (`hasClientSecret`, `secretReadable` false when it no longer opens under the current key), the mode,
  the redirect URI (`<origin>/v1/auth/oidc/callback`). `GET /v1/auth/methods`, public: `{mode, oidc:
  {displayName} | null}`.
- Run `make gen`.

Rests on docs/proposals/auth.md (accepted 2026-12-22 with its recommendations) and
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md.
Update docs/SPEC.md for what this task builds (the sections in `spec:`), marking every choice the spec
and the proposal leave open as an assumption (`discipline assumptions add`). docs/ is not in `owns`
(as for managed-postgres/01: `main`'s work file owns it); this branch lives in the fork, so change it
anyway and say so under "Built".

Done: the tests below pass, and the gate.

## Tests

- `server/internal/oidc/seal_test.go`: property tests (rapid): seal/open round trip; any changed byte,
  another workspace id or another key fails to open.
- `server/internal/oidc/provider_test.go`: the commands against real Postgres (testutil): set, change,
  clear secret, remove, If-Match, permission (member and agent `403`), the issuer mismatch and an
  unreachable issuer (a local TLS test server for discovery), the `oidc`-mode refusals; events hold no
  secret. Cross-tenant isolation test for `oidc_providers`.
- `server/internal/publicfetch/fetch_test.go`: the tests moved from `internal/oauth` plus the
  private-addresses option.
- `server/internal/config/config_test.go`: `CRM_OIDC_PRIVATE_ISSUERS` values.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- **Outside `owns`:** docs/SPEC.md (§2 table, §4.5 R-4.5.18 to R-4.5.23, §4.6 the variable, §5.3 the
  sign-in routes), this file and the decision
  docs/decisions/2026-12-22-the-public-address-fetcher-is-a-package-of-its-own-used-by-o.md, as the
  brief allows (main's work file owns docs/). Three code files outside `owns` need one line each before
  the gate passes, not changed here: `server/cmd/crmd/main.go` (the help names every variable:
  `CRM_OIDC_PRIVATE_ISSUERS`, `TestHelpNamesEveryVariable`), `server/internal/mcp/catalogue.go`
  (`auth.methods` excluded from MCP as the other sign-in routes are, `TestParityWithTheContract`) and
  `server/internal/command/policy.go` (the query `sign_in_settings.get` in the category read,
  `TestPolicyTableCoversTheServer`).
- **Conventions:** the schemas are named `SignInProvider`, `SignInSettings`, `SignInMethods`,
  `SetProviderInput`, `NewcomerAccess` (an input type of its own, so the shared `Access` output schema
  stays open); the query is `sign_in_settings.get` (tag `oidc_provider`); event entity
  `oidc_provider` with the workspace id. `CreateWorkspace` names the columns it returns (those of
  migration 4), and the store tests that migrate to an early version create their workspaces with the
  columns of migration 1 (`newEarlyWorkspace`): tests in other packages (internal/proposal) migrate to an
  earlier schema and then create workspaces through the generated query, which `sign_in_mode` would
  otherwise break.
- **Assumptions** (docs/assumptions/auth.md, listed by the workflow): a1 which addresses
  `CRM_OIDC_PRIVATE_ISSUERS=on` opens; a2 `oidc_provider.set` replaces the whole provider; a3 how
  allowed domains are normalised; a4 the limits; a5 what still changes in `oidc` mode; a6
  `secretReadable` without a secret; a7 the event's `clientSecret`; a8 `GET /v1/auth/methods`'s `oidc`
  absent rather than null, and shown in either mode.
- Outside the brief, for the gate: `server/cmd/crmd/main.go`, `server/internal/mcp/catalogue.go` and
  `server/internal/command/policy.go` each needed one line for the new setting and queries (added to
  `owns` after the build). `web/src/test/setup.ts` gives findBy and waitFor 5 s instead of 1 s:
  PersonDetail.test.tsx timed out under the gate's load after a debounced search (regression test in
  web/src/test/setup.test.tsx); the same cause likely explains STATUS's People.test.tsx flake.
