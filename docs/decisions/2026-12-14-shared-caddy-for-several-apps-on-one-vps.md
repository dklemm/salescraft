---
title: Shared Caddy for several apps on one VPS
date: 2026-12-14
kind: technical              # product | technical
decided-by: together         # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

"Caddy must support multiple apps running on same server." (Wille Faler, 2026-12-14)

## Decision

- One Caddy for the whole VPS, in its own Compose project, owns ports 80/443 and TLS for every app.
- Apps join a shared external Docker network; each app ships its own site block (the CRM's in `deploy/`),
  which the shared Caddyfile imports. The CRM's Compose file has no Caddy and publishes no ports.
- Workspace subdomains (`<workspace>.<domain>`) need a wildcard certificate: DNS challenge, so a Caddy
  build with the DNS provider's module.

## Alternatives turned down

- **A Caddy per app:** only one process can bind 80/443.
- **caddy-docker-proxy (labels):** less explicit than site files and one more moving part; can be revisited.
- **On-demand TLS per subdomain:** needs an "ask" endpoint and issues a certificate per workspace; the
  wildcard is simpler while workspaces live under one domain.
