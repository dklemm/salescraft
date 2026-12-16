---
title: 'A command''s REST body limit is its Info.MaxBody'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [§5.3, R-3.9.8]                     # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/commands_test.go (TestCommandBodyLimit), server/internal/command/bodylimit_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/09             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/09: `import.upload` carries a file of up to 5 MiB base64-encoded in JSON, over the REST adapter's 1 MiB body limit (docs/proposals/inbound.md: "`command.Info.MaxBody` (default 1 MiB), honoured by the REST adapter").

## Decision

`command.Info.MaxBody` (bytes; 0 is `command.DefaultMaxBody`, 1 MiB; negative panics at Define) is read by the REST adapter for each command; the contract's 413 description names each command's limit. `import.upload` sets 7 MiB (5 MiB base64-encoded plus the JSON around it).

## Alternatives turned down

- A multipart upload endpoint outside the command layer: a second write path past the command layer (CLAUDE.md "Every change is a command") and a second input format for MCP.
- Raising the global limit: every command would accept 7 MiB bodies, widening what an unauthenticated or rate-limited caller can make the server read.
