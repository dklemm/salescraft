---
title: "Test containers start again when rootless Docker's published port clashes"
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: []                     # the docs/SPEC.md section(s)
tests: [server/internal/testutil/start_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/06          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

`make test-server` failed once while building task foundation/06: `TestSMTPMailerSTARTTLSAndAuth` →
`secure Mailpit: start container: … rootlessport listen tcp 0.0.0.0:37919: bind: address already in
use`. Three reruns passed. Rootless Docker picks the host port in its own network namespace and
rootlesskit binds it on the host afterwards; another process can take the port in between.

## Decision

The test harness (`server/internal/testutil`) starts every container (Postgres, Mailpit, the secure
Mailpit) through `runContainer`: a start that fails with "address already in use" is removed and
started again, with a new random port, up to 3 attempts in all; any other failure, a canceled
context, or the third clash is returned as before. A regression test drives it with the recorded
error.

## Alternatives turned down

- Publishing no ports (the sandbox dials the container's own address anyway): CI's GitHub runners
  reach the containers through the published ports.
- Fixed host ports: clash with parallel test packages and other projects on the host.
- Rerunning the failed test package: hides the cause instead of handling it.
