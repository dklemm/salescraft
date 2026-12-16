---
title: proposals.list leaves out the proposed input; MCP and every adapter run commands through app.NewLayer (agent policy)
proposal: docs/proposals/agents.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/proposal/, server/internal/app/, api/, web/src/api/generated/, docs/SPEC.md, server/internal/mcp/, server/cmd/crmd/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [agents/03, agents/09]      # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [server/internal/proposal/proposal_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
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
