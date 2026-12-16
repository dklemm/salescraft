---
title: 'The outreach_eligibility view decides through a SECURITY DEFINER function, pinned to outreach.Check by a property test'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents/analysis]      # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-3.13.10, docs/SPEC.md R-3.14.2]                     # the docs/SPEC.md section(s)
tests: [server/internal/analysis/eligibility_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/08              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building task agents/08: docs/proposals/agents.md §3.6 lists the view `outreach_eligibility` (person ×
line × channel, from `outreach_decide`), and §4 turned down a second copy of the decision in SQL. The
facts the rules decide on (jurisdiction candidates and standings, R-3.14.2) are collected in Go
(`outreach.Collect`), and a function called from a view runs as the reader: `outreach_decide` reads the
rule tables, which `crm_query` may not read.

## Decision

- The decision stays `outreach_decide`'s. The view collects the jurisdiction candidates itself (the
  view's own reads run as its owner), and calls `app_outreach_rules(person, line, channel, countries)`,
  a SQL function that is `SECURITY DEFINER` with a fixed search path: it reads the standings (the
  person's relationship with the line, else their organisations', else cold and prospect) and answers the
  keys of the rules `outreach_decide` denies with, each once in its order. It runs as the migration
  owner, held to row-level security like the views, so in the transaction's workspace only;
  `crm_query` has EXECUTE on it but cannot name it (no USAGE on `public`), only read it through the view.
- The facts collection is therefore written twice (Go and SQL). `TestEligibilityViewAgreesWithTheRules`
  (rapid, real Postgres) pins the two together: for drawn people, organisations, countries, email TLDs,
  relationships, verified countries and a workspace rule, on every channel, the view answers what
  `outreach.Check` does (allowance, rules in order, candidates, their source).

## Alternatives turned down

- **Granting `crm_query` SELECT on the rule tables:** gives the query role access to `public`, which the
  design keeps from it.
- **A set-returning function (or `outreach_decide` itself) in the view's FROM:** sqlc, which reads the
  migrations' schema, cannot resolve its output columns in a view, and `make gen` fails.
- **Moving `outreach.Collect` into SQL so Go calls the same function:** a change to the outreach
  package, outside this task; a later task may do it and keep the property test.

## Conventions taken during the build

- People only (not organisations), lines not archived, the four channels; columns `allowed`, `rules`,
  `countries`, `country_source` (`record`, `email_domain`, `unknown`, as `outreach.CountrySource`).
