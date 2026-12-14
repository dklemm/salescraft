# Assumptions: CRM core (lines, pipelines, people, organisations, deals and board, activities, notes, Today, custom fields, audit trail, search)

Proposal: [docs/proposals/crm-core.md](../proposals/crm-core.md) · its tasks: `discipline tasks list --proposal crm-core`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. When does a deal rot?** — built (docs/proposals/crm-core.md §Q1)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] when nothing has touched it (a stage change or a completed activity) for its stage's rotting threshold in days, like Pipedrive _(recommended, built)_
  - [ ] when it has been in its current stage longer than the threshold, whatever happened meanwhile
  - [ ] Other:

- [ ] **A2. Lost reasons:** — built (docs/proposals/crm-core.md §Q2)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] a list per workspace kept in settings (seeded with "Price", "Timing", "Chose a competitor", "No budget", "No response", "Other"), required when marking a deal lost, with an optional comment _(recommended, built)_
  - [ ] free text only
  - [ ] Other:

- [ ] **A3. Does creating a business line create its first pipeline?** — built (docs/proposals/crm-core.md §Q3)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] yes, the dialog offers a template (consulting, SaaS sales, generic, or none) and creates both in one step _(recommended, built)_
  - [ ] no, pipelines are always created separately
  - [ ] Other:

- [ ] **A4. Custom fields for one business line:** — built (docs/proposals/crm-core.md §Q4)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] only on records that belong to a line (relationships, deals, leads); person and organisation fields are workspace-wide, and line-specific facts about a person go on their relationship _(recommended, built)_
  - [ ] also on people and organisations, shown only to people who can see that line
  - [ ] Other:

- [ ] **A5. When merging two people or organisations that both have a relationship with the same line, which wins?** — built (docs/proposals/crm-core.md §Q5)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] the survivor's status, basis and owner; tags united; `do_not_contact` from either side always wins _(recommended, built)_
  - [ ] the person merging chooses per line in the dialog
  - [ ] Other:

- [ ] **A6. How are deals ordered in a board column?** — built (docs/proposals/crm-core.md §Q6)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] by hand (drag), new deals at the top _(recommended, built)_
  - [ ] a fixed sort (expected close date, then value); dragging only changes stage
  - [ ] Other:

- [ ] **A7. Who can own a deal or be assigned an activity?** — built (docs/proposals/crm-core.md §Q7)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] members with access to the record's line; agents are never owners in v0.1 _(recommended, built)_
  - [ ] members and agents
  - [ ] Other:

- [ ] **A8. Demo data:** — built (docs/proposals/crm-core.md §Q8)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] only through `crmd admin seed-demo` into a workspace without CRM data, fictional names on reserved `.example` domains _(recommended, built)_
  - [ ] also a "Load sample data" button for new workspaces in the app
  - [ ] Other:

- [ ] **A9. What does global search cover?** — built (docs/proposals/crm-core.md §Q9)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] names, emails, phones, domains and deal titles (leads join with `inbound`), typo-tolerant _(recommended, built)_
  - [ ] also the text of notes and activities
  - [ ] Other:

- [ ] **A10. Contact basis of a relationship created by hand:** — built (docs/proposals/crm-core.md §Q10)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] `cold` unless the person chooses another, the safe default for the outreach rules _(recommended, built)_
  - [ ] a required choice every time
  - [ ] Other:

- [ ] **A11. Weighted value of a deal:** — built (docs/proposals/crm-core.md §Q11)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] value × its stage's win probability _(recommended, built)_
  - [ ] as (a), but a deal may override the probability
  - [ ] Other:

## Settled
