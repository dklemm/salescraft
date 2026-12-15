---
title: The command layer runs a transaction again when Postgres aborts it as a deadlock victim
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [commands]             # one or two of the spec's areas, e.g. invoicing
spec: ["3.12"]               # the docs/SPEC.md section(s)
tests: [server/internal/command/retry_test.go, server/internal/contact/merge_deadlock_test.go, server/internal/store/catalogue_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/07            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The review loop (finding delta1#1 on crm-core/07, merge and search) found that the share locks
`LivePeople` / `LiveOrganisations` take on the records a person_ref or org_ref value names (so a merge
or delete of them either sees the new reference or refuses it, R-3.3.8) reverse the lock order against
a merge: `person.update` holds the holder and waits for the referenced person, while `person.merge`
holds that person and waits to rewrite the holder. Postgres breaks the cycle with 40P01, which reached
the caller as a 500 and an error log. Two updates whose references name each other's record cycle the
same way, and a merge discovers the holders it must rewrite only once it holds the merged record, so no
single lock order covers every command.

## Decision

`command.Layer.Run` runs a command's transaction again from the start when Postgres aborted it with
40P01 (deadlock) or 40001 (serialization failure), recognised by `store.Transient`, up to three more
times; the fourth abort is returned as the failure it is. The aborted transaction rolled back
everything, so the next run sees the other command's committed result (and a stale `If-Match`, a merged
reference or a deleted record is then refused as usual). A retry is recorded as a span event
(`command.retry`), never logged as an error. Commands still lock in one order wherever they can; the
retry handles the cycles that cannot be ordered away.

## Alternatives turned down

- **Share-lock the referenced records before the command's own record:** fixes the update against a
  merge, but two updates whose references name each other still cycle, and it would mean validating
  references before the record is read; a retry is needed anyway.
- **Drop the share locks (`FOR KEY SHARE` or none):** a merge or delete could then miss a reference
  written meanwhile, leaving a person_ref naming a merged or deleted record (R-3.3.8).
- **Retry in each handler that can deadlock:** the handler runs inside the transaction Postgres aborted;
  only the layer, which owns the transaction, can run it again.
- **SERIALIZABLE isolation** (turned down already for dedupe,
  docs/decisions/2026-12-14-contact-dedupe-serialised-by-a-transaction-advisory-lock-per.md): every
  transaction stays READ COMMITTED; the retry only answers aborts Postgres already makes there.

## Conventions taken during the build

- A handler with an effect outside the transaction (`invite.create` sends its email last) may repeat it
  when the transaction is aborted after it; the first email's token was rolled back with it, so only
  the last one works.
