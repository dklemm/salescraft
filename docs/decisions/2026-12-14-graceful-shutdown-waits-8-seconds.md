---
title: Graceful shutdown waits 8 seconds
date: 2026-12-14
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: 'foundation#a5'        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Assumption A5 of docs/assumptions/foundation.md. Wille Faler, 2026-12-14: "ok".

## Decision

On SIGTERM or SIGINT, requests in flight get up to 8 s (fixed), under Docker's default 10 s before SIGKILL.

## Alternatives turned down

- **Configurable by an environment variable:** no need yet.
- **30 s:** longer than Docker waits before SIGKILL.
