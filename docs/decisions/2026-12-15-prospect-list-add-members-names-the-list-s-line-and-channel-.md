---
title: "prospect_list.add_members names the list's line and channel, so its outreach targets need no read"
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [outbound]             # one or two of the spec's areas, e.g. invoicing
spec: ["3.11", "3.14"]       # the docs/SPEC.md section(s)
tests: [server/internal/prospect/lists_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/11             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building inbound/11: `prospect_list.add_members` is an outreach command whose targets are "each
member on the list's channel" (docs/proposals/inbound.md §3), but the outreach hook
(`command.OutreachScoped.OutreachTargets()`, decision
2026-12-15-outreach-hook-outreachtargets-on-the-input-enforced-when-the.md) is a method of the input,
with no access to the database: the input holds only the list's id.

## Decision

The input carries `businessLineId` and `channel` as the caller read them from the list. The handler
refuses a line that is not the list's (`422 prospect_list_other_line`) and a channel that is not the
list's (`409 prospect_list_channel_mismatch`, a stale read), so the targets the outreach check reads
are always the ones the command acts on. The input also implements `LineScoped`, so line access is
checked before the transaction.

## Alternatives turned down

- Leaving the targets to the agents proposal's in-transaction check, which would read the list: the
  hook would then not describe this command's targets, and the registry's guarantee (every outreach
  command says whom it reaches) would hold in name only.
- An optional `channel` defaulting to the list's: the targets would be wrong whenever it is left out.
