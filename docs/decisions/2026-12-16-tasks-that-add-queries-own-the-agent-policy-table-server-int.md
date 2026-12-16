---
title: Tasks that add queries own the agent policy table (server/internal/command/policy.go)
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents]                     # one or two of the spec's areas, e.g. invoicing
spec: []                     # the docs/SPEC.md section(s)
tests: [server/internal/command/registry_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents#a17        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

agents/01 added TestPolicyTableCoversTheServer: every query in app.Queries needs a read entry in the
private policyCategories map in server/internal/command/policy.go. Later tasks that add queries do not
own server/internal/command/, so their builders stopped: agents/02 and agents/04 raised it as blocking
questions (docs/assumptions/agents.md#a17, #a18), and reports/02 failed verification on it. It is a
technical choice of which task edits which path, invisible to users and reversible, so the agent
settles it (CLAUDE.md: agents decide technical, reversible choices; the bar for blocking is not met).

## Decision

Every task that adds a query also owns server/internal/command/policy.go and adds the query's
`CategoryRead` entry there, in the "Every query reads: auto" block. Added to the owns of agents/02,
04, 06, 07, 08 and reports/02, 03, 04 (agents/03 and agents/05 own server/internal/command/ already).
reports/02's two entries (forecast, win_loss) were added by the agent when its verification failed.
The same rule settles agents#a36: agents/05 wires its in-transaction outreach check into crmd's layer
(app.NewLayer), so it owns server/internal/app/, and server/internal/demo/ for demo data the new check
would refuse. And agents#a57: agents/08 adds the crm_query role (NOLOGIN, no RLS bypass) that its
analytics views are granted to, so it owns server/internal/testutil/ (the test cluster's roles) and
deploy/ (db-init and its README), where the cluster's roles are created. And agents#a71: agents/10 adds oauth_requests.get and
oauth_grants.list, so it owns command/policy.go and server/internal/mcp/ (the parity test's tool
catalogue and exclusions).

## Alternatives turned down

- Leave the queries out of agents/02 and agents/04 and add them in agents/03 or agents/05: splits
  one feature across tasks, and those tasks' builders would add queries they did not build.
- Open the policy table to registration from feature packages: a fail-closed central table, reviewed
  in one place, is the point of the test (agents are untrusted; policy is enforced on the server);
  registration would spread security-relevant categories across packages for no gain.
