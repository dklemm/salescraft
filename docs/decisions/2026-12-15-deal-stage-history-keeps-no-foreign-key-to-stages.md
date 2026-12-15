---
title: Deal stage history keeps no foreign key to stages
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm/deals]            # one or two of the spec's areas, e.g. invoicing
spec: [§4.4, R-3.6.3]                     # the docs/SPEC.md section(s)
tests: [server/internal/store/deals_test.go, server/internal/deal/deal_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/05            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/05: every stage change is recorded for stage conversion reports, and stage.delete removes stages.

## Decision

`deal_stage_changes` references its deal but not its stages: `from_stage_id` and `to_stage_id` are plain uuids, so the history of a deal outlives a deleted stage and reports can still count the change. The app role may only SELECT and INSERT it (append-only).

## Alternatives turned down

- A foreign key with `ON DELETE SET NULL`: loses which stage a deal came from, which is what conversion reports need.
- A foreign key that blocks deleting a stage with history: no stage that ever held a deal could be deleted.
- Soft-deleting stages instead: stage.delete already removes stages (crm-core/02); changing that is outside this task.
