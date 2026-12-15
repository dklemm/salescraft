---
title: 'The gate runs the browser journeys: make check includes make e2e'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [infra]                     # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]                     # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/12           # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/12 (Today replaces Home) passed `make check` and `discipline tasks built --strict` while it
broke five browser journeys: `make check` did not run `make e2e`, so nothing a builder or the build loop
runs locally saw them. CI runs e2e as a separate job, but agents never push, so CI sees it only later.

## Decision

`make check` = `make check-static` (the former gate: build, lint, tests with coverage, vulnerabilities,
duplication, discipline check) + `make e2e`. The gate in `.claude/review/project.json` stays `make check`,
so every task's verification runs the journeys. CI's gate job runs `make check-static` beside its own e2e
job, so CI does not run the journeys twice. Cost: about a minute per gate run.

## Alternatives turned down

- Leave e2e out of the gate and run it by hand after web tasks: that is how five failures slipped through.
- A separate gate command for web tasks only: server changes (error codes, logs) broke journeys too
  (crmd's log scan caught the abandoned-request 500s).

## In the spec

CLAUDE.md "Commands"; docs/SPEC.md §4.6 (browser end-to-end suite).
