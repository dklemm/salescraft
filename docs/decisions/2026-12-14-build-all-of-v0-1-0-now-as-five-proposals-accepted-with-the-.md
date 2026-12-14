---
title: 'Build all of v0.1.0 now, as five proposals accepted with the agent''s recommendations'
date: 2026-12-14
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [process]              # one or two of the spec's areas, e.g. invoicing
spec: ['§7 Phases']                     # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

After seeing the foundation running on 2026-12-14, Wille: "It's literally empty. ... Please shut it down,
and build the entire scope of the app, using discipline." Asked how much and how to approve, he chose
"All of v0.1.0" and "Accept with recommendations" (2026-12-14).

## Decision

- Build everything in docs/SPEC.md §7 "v0.1.0: the core" that the foundation did not, as five proposals
  in this order: `design-system` (look and feel, applied to the existing screens), `crm-core` (lines,
  products, pipelines, people, organisations, deals and board, activities, notes, Today, custom fields,
  audit trail), `inbound` (leads inbox, CSV import, capture API, product ingest, PQL rules, prospect lists,
  logged outbound), `agents` (principals, tokens, OAuth, MCP, policies, approval queue, insights, analysis
  tools, outreach rules by jurisdiction), `reports`.
- The agent writes each proposal and accepts it with its recommended answers; every open question is built
  on the recommendation and listed in docs/assumptions/<proposal>.md for Wille to confirm or change by
  ticking. The build loop builds the tasks unattended (standing permission in CLAUDE.md).
- v0.2 (CLI, email and calendar sync, engagements and subscriptions, Stripe, webhooks) waits until Wille
  has used v0.1.0.

## Alternatives turned down

- v0.1.0 and v0.2 together: sync and Stripe need real accounts to test end to end, and v0.2 should follow
  use of v0.1.0.
- Only the CRM core first, then show it: slower to a usable whole; Wille asked for the entire scope.
- Review each proposal before building: Wille chose to confirm afterwards through the assumptions.
