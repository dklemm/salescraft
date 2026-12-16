---
title: Postgres runs with max_locks_per_transaction 1024 for the largest import
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound, deploy]      # one or two of the spec's areas, e.g. invoicing
spec: ["§4.6 Compose", "R-3.9.10"]                   # the docs/SPEC.md section(s)
tests: [server/internal/csvimport/commands_test.go TestLargestImportLocks, server/internal/csvimport/commands_test.go TestRunsAtOnceAreCapped, server/internal/command/concurrency_test.go TestMaxConcurrent, server/internal/csvimport/commands_test.go TestComposeLockTable, server/internal/testutil/postgres_test.go TestLockSettingError]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/09             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Review finding server-inbound#1 (performance, high): `import.run` applies every row in one transaction,
and crm-core's entry points take a transaction-scoped advisory lock per email address, domain and
relationship subject they claim (the dedupe locks). A leads import of 10,000 rows with new people,
organisations and relationships holds about 40,000 of them until it commits. The stock Postgres image
has room for about 7,700 (64 x ~120 backends), so the largest file the spec accepts would fail with
`out of shared memory` (53200). The test container hid it with `max_connections=500`.

## Decision

`deploy/compose.yml` starts Postgres with `max_locks_per_transaction=1024` (about 120,000 slots with
the default `max_connections`, room for two worst-case imports at once besides everything else; a few
tens of MiB of shared memory). The test container runs with the same value
(`testutil.MaxLocksPerTransaction`, pinned to the compose file by `TestComposeLockTable`) and refuses
a reused container started with another (`checkSettings`). `TestLargestImportLocks` pauses a
worst-case import on its last row, counts the advisory locks it holds (4 per row) and checks that the
largest file at that rate fits twice over in production's lock table.

The server holds to that number (review finding infra#1, 2026-12-16): nothing else limited how many
imports of different uploads, workspaces or tenants run at once, so three large ones started together
by members with permission `data` would fill the table for every tenant. `import.run` is defined with
`command.Def.MaxConcurrent(csvimport.MaxConcurrentRuns)` (2): crmd runs at most two at once, and
a further run waits for one to end before its transaction begins (holding no connection and no lock),
as two runs of one import already take turns. `TestLargestImportLocks` checks the largest import fits
`MaxConcurrentRuns` times in the lock table; `TestRunsAtOnceAreCapped` starts three runs and checks only
two are in their transactions at once. The cap is in-process, which holds while a deployment runs one
crmd (§4.6); more than one would need a cap in Postgres (an advisory lock on one of two fixed keys
taken before the transaction, held on a connection of its own), turned down for now as a second
moving part a single process does not need.

## Alternatives turned down

- Bucket the dedupe lock keys (hash modulo a fixed count) so a transaction holds a bounded number:
  a large import would then hold nearly every bucket for its whole run and stall every other contact
  write of the workspace, and the sorted-order rule that keeps writers from deadlocking would have to
  move from keys to buckets in crm-core.
- Skip crm-core's dedupe locks in the import under one import-wide lock: concurrent `person.create`
  and `organisation.create` would no longer see the import's addresses and domains, breaking dedupe.
- Split the run into several transactions: the spec makes a run one transaction with one event.
- 512: about 60,000 slots, room for one worst-case import only.
