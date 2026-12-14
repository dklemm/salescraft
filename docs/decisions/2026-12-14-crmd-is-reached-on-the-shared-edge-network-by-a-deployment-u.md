---
title: crmd is reached on the shared edge network by a deployment-unique alias
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]                # the docs/SPEC.md section(s)
tests: [scripts/deploy_test.sh]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Review finding infra#3: the shared Caddy's site block proxied to the bare service name `crmd:8080`.
Compose registers every service name as a DNS alias on each network the service joins, and the `edge`
network is shared by every app on the server, so any other container answering to `crmd` there (a
staging CRM under another project name, another app's `crmd` service) would get part of the CRM's
traffic: passwords, session cookies, CSRF tokens.

## Decision

crmd joins `edge` with an explicit alias, `${CRM_EDGE_ALIAS:-crm-crmd}` (listed in
`deploy/.env.example`), and the site block proxies to `{$CRM_EDGE_ALIAS:crm-crmd}:8080`; the shared
Caddy's environment carries the same `CRM_EDGE_ALIAS`. Each deployment of the CRM on one server sets
its own alias. `scripts/deploy_test.sh` checks that crmd has the alias on edge and that the site block
proxies to the same variable with the same default.

## Alternatives turned down

- Keep `crmd:8080` and only warn in the README that one edge network carries one `crmd`: relies on
  every operator reading it, and a collision fails silently by splitting traffic.
- A fixed alias with no variable: two CRM deployments on one server would collide again.
