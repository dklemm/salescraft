---
title: proposals.list leaves out the proposed input; MCP and every adapter run commands through app.NewLayer (agent policy)
proposal: docs/proposals/agents.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/proposal/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/mcp/, server/cmd/crmd/, server/internal/httpapi/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/03, agents/09] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/proposal/proposal_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-16T15:50:37.714Z'
base: d684bf9de64ef43357f6064c1e9f7da55e41bd6c
built: '2026-12-16T16:07:39.400Z'
built-tree: 97a9387ca61ebd84f510e3031a06c5c38a368314
units: [api-contract, server-agents, server-core, web]
blocked-by:
---

## Brief

Left from agents/03.
- A proposal stores the agent's full input. For `import.upload` (category other, so proposed) that is
  the file itself, up to 7 MiB, and today it comes back in every `proposals.list` row. The list leaves
  the input out (a size and a summary instead); `proposals.get` keeps it. Contract (`make gen`),
  spec, tests against the real database.
- The agent policy is applied through `app.NewLayer` (and main.go), not `command.DefaultChecks`, because
  making it the default breaks tests outside agents/03's paths (activity/actors_test.go,
  contact/review_rules_test.go, csvimport/commands_test.go). Add a test that every adapter crmd mounts
  (REST now, MCP once agents/09 lands) runs agents' commands through the policy layer.

## Tests

<!-- How this task proves it works: the acceptance tests (named in `acceptance:`, which must exist and
change with the task), and the kinds it needs: property or fuzz tests for parsers, conversions and
invariants; tests against the real service for code that talks to one (E5); a regression test that
fails without the fix. `discipline tasks built` refuses code changed without a test, unless waived
with the reason (`--no-tests "<reason>"`). -->

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `proposals.list` answers `proposal.ListedProposal` (no `input`; `inputBytes`, `inputSummary` from
  `proposal.Summarize`); `proposals.get` unchanged. Decision
  `2026-12-16-proposals-list-leaves-out-the-proposed-input-its-size-and-a-.md`; the summary's limits
  (200 characters, 20 items) are assumed (agents#a72). The breaking change is accepted in
  `api/oasdiff-ignore.txt`.
- The brief's example no longer holds: since agents#a28 `import.upload` is never proposed; the list
  still left inputs of up to 1 MiB in every row.
- The policy layer: `app.MountCRM` (what crmd serve calls) already built its layer with `app.NewLayer`,
  and MCP is mounted on the same runner. `cmd/crmd/policy_test.go` runs `crmd serve` and checks over
  every adapter (REST, MCP) that a denied command is 403 agent_policy_denied and a proposed one a
  Proposal that did not run; it fails when `NewLayer` leaves `PolicyChecks` out.
- The list queries still read each whole input from the database (store queries are outside this
  task's paths).
