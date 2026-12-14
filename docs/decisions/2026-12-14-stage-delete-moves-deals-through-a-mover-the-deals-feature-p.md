---
title: stage.delete moves deals through a mover the deals feature provides
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm, architecture]    # one or two of the spec's areas, e.g. invoicing
spec: ['§3.2']                # the docs/SPEC.md section(s)
tests: [server/internal/pipeline/pipeline_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/02            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/02 builds `stage.delete` (`moveDealsTo` required when the stage holds deals,
docs/proposals/crm-core.md §3.3) in `server/internal/pipeline`, before deals exist; the deals step
(crm-core/05) owns `server/internal/deal/` and not this package.

## Decision

`pipeline.Commands(moveDeals pipeline.StageDealsMover)` builds `stage.delete` with a function that
moves a stage's deals to another stage of its pipeline in the command's transaction. `stage.delete`
checks `moveDealsTo` (another stage of the same pipeline, else `422 invalid_input`), calls the mover
when one is given, then deletes the stage; a foreign-key refusal (deals still in it) is `409
stage_has_deals`. `app.Commands` passes nil until the deals feature provides its mover.

## Alternatives turned down

- **`stage.delete` in the deal package:** splits the stage commands across two packages and makes
  the catalogue depend on deals for one command.
- **The pipeline package moving deals with its own SQL:** the deals table and its rules (stage
  history, ranks) belong to the deals feature; duplicating them here would put deal rules in two places.
- **Leaving `moveDealsTo` out until deals exist:** the deals step could then not add it without editing
  this package, outside its paths.
