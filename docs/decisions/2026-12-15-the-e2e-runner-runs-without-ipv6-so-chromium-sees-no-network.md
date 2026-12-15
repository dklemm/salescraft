---
title: 'The e2e runner runs without IPv6, so Chromium sees no network change mid-run'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [infra]                # one or two of the spec's areas, e.g. invoicing
spec: []                     # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

`make e2e` failed intermittently in the owner setup: every asset request failed with
net::ERR_NETWORK_CHANGED. The stack's network is IPv4 only, but a new container's eth0 still gets an IPv6
link-local address that stays tentative for 1.5-2 s while duplicate address detection runs; Chromium
takes the change as a network change and fails the requests in flight.

## Decision

scripts/e2e.sh starts the Playwright runner with `--sysctl net.ipv6.conf.all.disable_ipv6=1`. Nothing in
the run uses IPv6; Playwright talks to its browsers over pipes. Pinned by `check_runner_no_ipv6` in
scripts/deploy_test.sh. Also: stack_cleanup no longer prints crmd's log tail once the log was found
clean, so a Playwright failure ends with Playwright's own summary (a declared CSP log line printed after
an unrelated failure had been misread as the cause).

## Alternatives turned down

- Retrying the first page load or Playwright retries: hides the cause (every failure is ours).
- Waiting for DAD to finish before starting: depends on timing; turning IPv6 off removes the change.
- An IPv6-enabled stack network: nothing needs IPv6, and the address still changes while DAD runs.

## In the spec

docs/SPEC.md §4.6 (browser end-to-end suite).
