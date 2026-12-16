---
title: 'Client ID Metadata Documents are fetched with the address checked at connect time and cached in memory'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents]               # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-3.13.13]
tests: [server/internal/oauth/cimd_test.go, server/internal/oauth/fuzz_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/10              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building agents/10: a `client_id` that is an https URL makes crmd fetch a URL a stranger chose, before
anyone is signed in (the proposal: "public addresses only, 5 s, 16 KiB, cached 24 h"). That is a
server-side request forgery surface the MCP specification's security considerations name.

## Decision

- `oauth.Fetcher` uses its own `http.Client`: no proxy from the environment, no redirects followed, a 5 s
  timeout, the body read up to 16 KiB + 1 and refused beyond, https only.
- The address is checked in the dialer's `Control` function, on the address actually connected to, so a
  name that resolves to a public address when checked and a private one when connected (DNS rebinding)
  is refused too. `oauth.PublicAddress` refuses loopback, private, link-local, unspecified, multicast,
  CGNAT, benchmarking, documentation, NAT64, 6to4 and other special-purpose ranges, and IPv4-mapped forms
  of them.
- Documents read are kept in a map in crmd's memory for 24 hours (at most 1024, the oldest dropped);
  refusals are not kept, so a client that fixes its document is read again at once. Each crmd process
  has its own cache; nothing is stored in the database.
- Tests swap the address check and the TLS roots by option (`WithAddressCheck`, `WithTLSConfig`), and
  `cimd_test.go` checks that the default fetcher refuses the test's loopback server.

## Alternatives turned down

- Resolving the name first and checking the addresses before connecting: open to DNS rebinding between
  the check and the connection.
- Caching documents in Postgres: a tenant table for data that is public and the same for every
  workspace, and a write per fetch; a restart costing one fetch per client is cheap.
- Following redirects with each hop checked: the draft does not need them, and each hop is one more
  request a stranger steers.
