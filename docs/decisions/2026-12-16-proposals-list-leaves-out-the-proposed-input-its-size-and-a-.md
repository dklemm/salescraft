---
title: 'proposals.list leaves out the proposed input: its size and a summary shortened at read time'
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [agents, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["3.13"]               # the docs/SPEC.md section(s)
tests: [server/internal/proposal/proposal_test.go, server/internal/proposal/summary_test.go, server/internal/app/proposals_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: agents/13              # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

agents/13's brief (left from agents/03): "A proposal stores the agent's full input. For `import.upload`
[...] that is the file itself, up to 7 MiB, and today it comes back in every `proposals.list` row. The
list leaves the input out (a size and a summary instead); `proposals.get` keeps it." Since agents/03, a
command whose input is kept off the event log (`import.upload`) is never proposed (R-3.12.4,
docs/assumptions/agents.md#a28), but any other command's input still takes up to its body limit (1 MiB
by default), and a page holds up to 1,000 proposals.

## Decision

- `proposals.list` answers `proposal.ListedProposal`: every field of `command.Proposal` but `input`, and
  `inputBytes` (the input's size in bytes of compact JSON, as `proposals.get` answers it) and
  `inputSummary` (`proposal.Summarize`: the input with every string cut to 200 characters, the last an
  ellipsis, and every array to its first 20 items; object keys all kept). `proposals.get` is unchanged.
- The summary is computed when the list is read, in `server/internal/proposal`, from the stored input;
  the list queries (`ListLiveProposals`, `ListSettledProposals`) still read the whole row.
- The preview is listed whole: it is what the command answered, bounded by the command's own output.

## Alternatives turned down

- **The summary as the command's event arguments (its `EventArguments`) when it has them, read through
  the registry:** built first, then dropped: since #a28 no proposed input has event arguments, so the
  path could never run, and it tied the reader to the server's command registry.
- **Select `octet_length(input)` and leave `input` out in SQL:** would spare reading the inputs from the
  database at all, but `server/internal/store/queries/` is outside agents/13's paths; a later task that
  owns the store can do it (the reader then needs the summary stored or computed in SQL). That task is agents/14.
- **Store the summary with the proposal on the propose path:** needs a migration and the command
  package, both outside this task, and the summary rule would be frozen per row.
- **Leave `inputSummary` out (size only):** a person scanning the list would see no hint of what the
  command does beyond the preview; the brief asked for a summary.
