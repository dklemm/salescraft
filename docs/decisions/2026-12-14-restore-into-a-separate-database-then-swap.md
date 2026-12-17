---
title: Restore into a separate database, then swap
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]                # the docs/SPEC.md section(s)
tests: [scripts/smoke.sh]    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/07          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

docs/SPEC.md §4.6 asks for nightly `pg_dump` backups "with a documented restore" (task foundation/07).

## Decision

- `scripts/backup.sh <dir>`: `pg_dump --format=custom` of `crm` as the superuser inside the postgres
  container, written atomically (a `.partial` file renamed when complete) with mode 0600, checked by
  reading the whole dump with `pg_restore --file=/dev/null`, and dumps older than `CRM_BACKUP_KEEP_DAYS`
  (default 14) deleted. (Amended 2026-12-17 by the agent: the check was `pg_restore --list`, which
  reads only the table of contents, so it passed a dump cut short after it, and exited before the
  Docker CLI had sent the rest of the dump, which printed "connection reset by peer" in every backup.)
- `scripts/restore.sh --yes <dump>`: stops crmd, restores into a new database `crm_restoring`, and only
  when that succeeds drops `crm` and renames `crm_restoring` to `crm`; starts crmd again either way. A
  scripted restore is what the smoke test runs, so the documented restore is tested.

## Alternatives turned down

- **Restore in place (drop `crm`, then `pg_restore`):** a dump that fails halfway leaves no database.
- **A documented manual procedure only:** untested; the smoke test could not prove it works.
- **Plain-SQL dumps:** larger, and `pg_restore --list` cannot check them.
