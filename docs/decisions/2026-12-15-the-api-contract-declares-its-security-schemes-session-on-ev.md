---
title: 'The API contract declares its security schemes: session on every command and query, bearer on every command'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [api/contract]         # one or two of the spec's areas, e.g. invoicing
spec: [R-3.9.2]              # the docs/SPEC.md section(s)
tests: [server/internal/app/capture_test.go (TestOpenAPIDeclaresTheSecuritySchemes)]
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Review findings server-inbound#8 and api-contract#3: capture.submit is called by other apps' backends
(Zapier, scripts), which generate clients from `api/openapi.yaml`, yet the contract declared no security
scheme. Bearer authentication appeared only in prose, so a generated client never sent
`Authorization: Bearer`, and nothing told a client that queries take the session alone.

## Decision

- `components.securitySchemes` declares `session` (apiKey in the cookie `__Host-crm_session`; `crm_session`
  over plain HTTP) and `bearer` (HTTP bearer). Every command operation lists both as alternatives;
  every query lists `session` alone. Sign-in, the ingest endpoint (HMAC-signed) and client error reports
  declare none, as before.
- httpapi declares both schemes generically; `app.OpenAPI` adds the capture token's prefix (`crmc_…`,
  as `bearerFormat`) and its rate, from `capture.TokenPrefix`, `RequestsPerMinute` and `RequestBurst`,
  so the published rate cannot drift from the one MountAPI enforces. The 429 description of each
  command refers to the scheme instead of repeating the numbers.
- `oasdiff` reports each operation as `api-security-anonymous-access-removed`. Nothing changed in
  behaviour: every one of them already answered 401 without credentials, and the contract now says so.
  The 115 lines are accepted once in `api/oasdiff-ignore.txt`; remove them once this change is the base
  of every check.

## Alternatives turned down

- Mark only capture.submit with `bearer`: every command authenticates a bearer token the same way (a
  capture token on another command is 403 forbidden, not 401), and later token kinds join the same
  prefix chain (decision 2026-12-15 bearer tokens); the scheme's description says capture tokens run
  capture.submit alone.
- A document-level `security`: it would wrongly cover sign-in and the ingest endpoint.
