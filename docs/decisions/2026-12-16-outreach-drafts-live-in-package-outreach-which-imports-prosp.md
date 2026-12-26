---
title: Outreach drafts live in package outreach, which imports prospect; eligibility is embedded by app
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [outreach, agents]     # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §3.11 R-3.11.6, docs/SPEC.md §3.14 R-3.14.5, R-3.14.7]                     # the docs/SPEC.md section(s)
tests: [server/internal/outreach/draft_test.go, server/internal/outreach/enforce_test.go, server/internal/app/outreach_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/05              # where it came from: docs/proposals/agents.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task agents/05: drafts (`outreach_draft.*`, docs/assumptions/agents.md#a9) are marked sent by logging
the touch in the same transaction, which is `touch.log`'s work in package prospect; and eligibility is
to be embedded in the person, organisation and prospect-list member outputs. The agents/04 note says
contact must not import outreach (outreach imports contact).

## Decision

- Drafts are commands of package `outreach` (`outreach.DraftCommands`, registered by app), which
  imports `prospect` for two exported pieces: `prospect.LogTouchIn` (touch.log's handler, run in the
  calling command's transaction) and `prospect.CheckMember` (the list-and-member check a touch naming a
  list makes). `prospect` does not import `outreach`.
- Eligibility is embedded by `app`: `app.PersonDetail` and `app.OrganisationDetail` wrap contact's
  outputs, `app.ListedMember` (since renamed `app.ProspectListMemberWithOutreach`) wraps a list member, each with an optional `outreach` field read through
  `outreach.Reader.InLines` / `OnChannel`. Embedded structs flatten in the OpenAPI schema, so the
  contract keeps the field names, and `OrganisationDetail` keeps its schema name.
- The outreach check (`outreach.Enforcer.Check`) share-locks each target (`deal.LivePerson` /
  `LiveOrganisation`) before it reads the facts: a deleted or unknown target is refused as the command
  would refuse it, and the person's or organisation's row (its country) cannot change until the command
  commits.
- `Tx.WithoutExpectedVersion`: marking a draft sent checks the draft's If-Match, then logs the touch
  through a Tx without it, so locking the touch's list does not compare the draft's version.

## Alternatives turned down

- **Drafts in package prospect, prospect importing outreach for members' eligibility:** the
  acceptance test is `server/internal/outreach/draft_test.go`, and drafts are outreach, not list work;
  either way one of the two packages imports the other, and only this direction lets prospect stay free
  of the rules.
- **Duplicating touch logging in outreach:** two copies of the activity-type registration and the
  member move, which would drift (E2).
- **The eligibility field inside `contact.Person` / `prospect.ProspectListMember`:** contact cannot
  import outreach; a field typed in command would move the rules' types out of their package.
- **Skipping a target the facts cannot find and letting the handler refuse it:** between the check's
  read and the handler's lock, a restored person would be reached unchecked.
