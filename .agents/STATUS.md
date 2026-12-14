# Status (last updated 2026-12-14)

<!-- What everyone shares: the roadmap and the shared open questions. A snapshot of
now, not a log: rewrite sections in place, never append history. Each branch's own continuation point
is in .agents/work/<branch>.md (`discipline work`), with who works on it and what it owns. Done roadmap items move to HISTORY.md the day
they are merged; answered questions become decisions in docs/decisions/; a follow-up not taken up
within a phase goes onto the roadmap or is dropped with a one-line reason. Budget: 150 lines
(`discipline handover`). -->

## Roadmap (in the user's order)

1. **Working method set up** (discipline 0.6.0): done 2026-12-14.
2. **v0.1.0** (docs/SPEC.md "Phases"): in progress on `main`; foundation proposal accepted and building. First proposal: the foundation (repo layout, gate targets,
   tenancy and auth, command layer and event log), then the pipeline board, then agents and MCP.
   Suggested by the agent, ordered by Wille on 2026-12-14 ("agree").

## Branches in flight

Not kept here: each branch's work file says who works on it, its roadmap item and what it owns, and
`discipline work --list` gathers them from git. (A table here would conflict on every merge.)

## State of the default branch

- **Built and verified:** no code yet; the gate is `discipline check` only.
- **Review:** `discipline review status` / `open`.

## Open questions for the user

- Licence: open source, open core or closed (Wille; undecided, the layout keeps all three open).
- Product name (Wille).

## Follow-ups and known issues

<!-- Things found along the way that are not on the roadmap yet. -->

## How to resume

1. Read `.agents/README.md` and the files it lists.
2. Check out your branch; `discipline work` prints (or creates) its work file. Continue from its
   continuation point.
3. Install the tools (see `ENVIRONMENT.md`), run the gate to confirm the tree is green, and check the
   review state.
