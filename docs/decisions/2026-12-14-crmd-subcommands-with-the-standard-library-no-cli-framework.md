---
title: 'crmd subcommands with the standard library, no CLI framework'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["4.2"]  # the docs/SPEC.md section(s)
tests: [server/cmd/crmd/main_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/01          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/01: `crmd` has subcommands `serve` (default) and `admin` (a placeholder group for
`crmd admin create-workspace` in task foundation/04).

## Decision

`server/cmd/crmd/main.go` dispatches on the first argument with a `switch`; `run(ctx, args, getenv,
stdout, stderr) int` holds everything but the process, so it is tested directly. Configuration comes
from environment variables only, so there are no flags yet. Admin subcommands parse their own flags
with the standard library's `flag` package when they come.

## Alternatives turned down

- **cobra (spf13/cobra)**: help generation and nested commands, but a dependency (plus pflag) for two
  commands without flags; revisit if the admin group grows past a handful of commands.
- **urfave/cli**: same trade-off.
