# Assumptions: Agents (principals, credentials, MCP, policy, approvals, insights, analysis, outreach rules)

Proposal: [docs/proposals/agents.md](../proposals/agents.md) · its tasks: `discipline tasks list --proposal agents`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. How long does a pending Proposal wait?** — built (docs/proposals/agents.md §Q1)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] 7 days, then it expires and the agent must propose again _(recommended, built)_
  - [ ] 30 days
  - [ ] until someone decides
  - [ ] Other:

- [ ] **A2. Who may connect an MCP client (OAuth) to the workspace?** — built (docs/proposals/agents.md §Q2)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] owners and admins, binding it to an existing or new Agent, as §2 gives agents to admins _(recommended, built)_
  - [ ] any member, as a personal agent limited to their own line access
  - [ ] Other:

- [ ] **A3. A contact with no known country and no country email domain (e.g. a gmail.com address, no organisation country): may they get cold email?** — built (docs/proposals/agents.md §Q3)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] no: an unknown jurisdiction counts as unverified, so cold email is denied until the country is set _(recommended, built)_
  - [ ] yes: rules apply only where a country is known
  - [ ] Other:

- [ ] **A4. Does "cold outreach is denied until the country is verified" cover every channel or only email?** — built (docs/proposals/agents.md §Q4)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] email only, like the rest of the default rule set; phone, LinkedIn and SMS are allowed except `do_not_contact` _(recommended, built)_
  - [ ] every channel
  - [ ] Other:

- [ ] **A5. Can a person override `do_not_contact`?** — built (docs/proposals/agents.md §Q5)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] no: change the relationship's status first, which is itself recorded _(recommended, built)_
  - [ ] yes, with a reason, like the other rules
  - [ ] Other:

- [ ] **A6. What can admins change about the rules in v0.1?** — built (docs/proposals/agents.md §Q6)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] mark countries verified and add workspace rules that only deny; the seeded rules stay as shipped _(recommended, built)_
  - [ ] verified countries only
  - [ ] full editing, including allow rules that loosen the seeded set
  - [ ] Other:

- [ ] **A7. What happens when a person accepts an Insight?** — built (docs/proposals/agents.md §Q7)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] its suggested commands become Proposals, opened in Approvals for a final click _(recommended, built)_
  - [ ] the suggestions run at once as approved by that person
  - [ ] Other:

- [ ] **A8. How long do API tokens live?** — built (docs/proposals/agents.md §Q8)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] 30, 90 (default) or 365 days, chosen at creation; none lives for ever _(recommended, built)_
  - [ ] the same plus "never expires"
  - [ ] Other:

- [ ] **A9. What is an agent's outreach draft?** — built (docs/proposals/agents.md §Q9)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] a stored draft on the person and the prospect list: copy it or open it in your mail app, then "Mark sent" logs the touch _(recommended, built)_
  - [ ] just a note on the person
  - [ ] Other:

- [ ] **A10. How do MCP clients register with the CRM's OAuth server?** — built (docs/proposals/agents.md §Q10)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] Client ID Metadata Documents (what the MCP spec now prefers) and Dynamic Client Registration for older clients _(recommended, built)_
  - [ ] Client ID Metadata Documents only
  - [ ] Dynamic Client Registration only
  - [ ] Other:

- [ ] **A11. Which tools does an agent see over MCP?** — built (docs/proposals/agents.md §Q11)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] only those it could run: commands denied to all agents or by its policy are hidden _(recommended, built)_
  - [ ] every tool, with denied ones refused when called
  - [ ] Other:

- [ ] **A12. Who may use the read-only SQL `query` tool?** — built (docs/proposals/agents.md §Q12)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] agents over MCP and anyone with the data permission over REST; no SQL console in the web app in v0.1 _(recommended, built)_
  - [ ] the same plus a SQL console for owners and admins
  - [ ] agents only
  - [ ] Other:

## Settled
