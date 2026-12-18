---
title: Fully open source under the MIT licence; no hosted paid service planned
date: 2026-12-18
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [product]              # one or two of the spec's areas, e.g. invoicing
spec: ["0. Purpose", "4.3", "7. Phases"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The licence was an open question in `.agents/STATUS.md` ("open source, open core or closed"). Asked how
the system is set up, Wille Faler said: "Ok, so basically, there are no hints of SaaS plans or anything,
just a route to first setup? That's good. I want to release this as fully open source." Asked which
licence, Wille chose MIT; asked whether the references to a paid hosted service should go, Wille chose
to remove them.

## Decision

- The whole repository is released under the MIT licence (`LICENSE` at the root). There is no open-core
  split and no paid edition: every feature, including later ones such as SSO and audit export, is part
  of the open-source product.
- No paid hosted service is planned, and the spec does not plan billing. This supersedes D1's "may be sold
  as a hosted SaaS" and D10 ("Billing for the hosted product waits until there is a customer") in
  `docs/decisions/2026-12-14-initial-product-decisions.md`.
- Hosted mode stays: one instance serving many workspaces on subdomains of `CRM_BASE_DOMAIN`, as a way
  for anyone to run the CRM for several teams. Workspaces are still created only by the operator
  (R-3.1.1); there is no self-serve sign-up.
- Every dependency must stay under a licence that MIT-licensed software can ship with. The web app's are
  checked in the gate (licence allow-list decision of 2026-12-14). The server's 50 Go modules were all
  MIT, Apache-2.0 or BSD on 2026-12-18.

## Alternatives turned down

- AGPL-3.0 (the recommendation offered): it stops closed hosted forks, but it puts off some users and
  contributors. MIT was chosen instead.
- Apache-2.0: it is permissive with an explicit patent grant. MIT was preferred for its simplicity.
- Open core or closed: turned down by "fully open source".
- Keeping the hosted-service plan and the "might become paid" package boundaries: turned down.

## Conventions taken during the build

- The copyright holder in `LICENSE` is Chaordic GmbH (Wille Faler, 2026-12-18: "Copyright should be
  Chaordic GmbH").
