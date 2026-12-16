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

- [ ] **A13. Which category, and so which default policy, do the data commands get that spec §3.13's defaults don't name?** — built (task agents/01 · server/internal/command/policy.go (policyCategories); docs/SPEC.md §3.13 R-3.13.1 (marker docs/assumptions/agents.md#a13))
  §3.13 names reads, notes, activities, lead creation, enrichment, moves, value changes, won/lost, conversions, merges and deletes. Everything else is placed on the safe side; per-agent overrides can change any of it.
  - [x] deal.create, the restores (deal, person, organisation, lead), prospect_list.archive/unarchive and import.upload/run/discard are 'other' (propose); lead.qualify/disqualify/reopen are 'move' (propose); deal.reopen is 'close' (propose); the whole of deal.update is 'value' (propose); person/organisation create and update, links, relationship.create/update, deal.add/remove_person and the prospect-list member commands are 'enrich' (auto); touch.log and activity.restore are 'activity' (auto); note.restore is 'note' (auto); capture.submit is 'lead_create' (auto); relationship.delete is 'delete' (deny) _(recommended, built)_
  - [ ] deal.create auto, like lead creation
  - [ ] lead.qualify/disqualify auto, so triage agents run without approval
  - [ ] Other:

- [ ] **A14. Where does a person's outreach override travel: in the outreach input or in Options plus a CRM-Outreach-Override header?** — built (task agents/01 · server/internal/command/layer.go (Options), server/internal/command/txcheck.go; docs/SPEC.md R-3.12.3 (marker #a14))
  inbound/01 already put the field in the API contract and left reconciling it to agents/01 and agents/05. One source avoids two carriers of the same reason; agents never override, so MCP needs neither.
  - [x] The outreach input's own field outreachOverride {reason}, as inbound/01 built and published it; Options gains only Rationale _(recommended, built)_
  - [ ] Options.OutreachOverride, filled from a CRM-Outreach-Override header, as the proposal wrote
  - [ ] Both, with a rule for when both are sent
  - [ ] Other:

- [ ] **A15. Until the propose path exists (agents/03), what does a 'propose' policy do?** — built (task agents/01 · server/internal/command/policy.go (ErrProposeInstead); docs/SPEC.md R-3.13.2 and §5.3 (marker #a15))
  agents/03 turns ErrProposeInstead into a Proposal (202). Until then, refusing is the safe side, and no agent actor exists before agents/02 anyway.
  - [x] Refuse with 403 approval_required: "deal.move needs a person's approval for agent Triage (policy)" _(recommended, built)_
  - [ ] Let the command run
  - [ ] Deny it as agent_policy_denied
  - [ ] Other:

- [ ] **A16. How is an over-long or malformed rationale refused?** — built (task agents/01 · server/internal/command/txcheck.go (ErrInvalidRationale), layer.go prepare; docs/SPEC.md R-3.12.3 (marker #a16))
  The proposal gives the 2,000-character limit but no code. Invalid UTF-8 would otherwise fail in Postgres as a 500 once agents/03 stores the rationale.
  - [x] One code, 422 invalid_rationale, for more than 2,000 characters or invalid UTF-8, checked before anything runs _(recommended, built)_
  - [ ] Separate codes for too long and invalid UTF-8
  - [ ] Truncate silently
  - [ ] Other:

- [ ] **A17. May agents/02 change server/internal/command/policy.go to give its new agent queries a category in the policy table, or should the queries be built by a task that owns server/internal/command/?** — built (task agents/02 · not blocking: a technical choice of paths, settled by the agent on 2026-12-16, docs/decisions/2026-12-16-tasks-that-add-queries-own-the-agent-policy-table-server-int.md; server/internal/command/policy.go (policyCategories) and server/internal/command/registry_test.go (TestPolicyTableCoversTheServer); docs/tasks/agents/02-agents-and-api-tokens.md (owns))
  agents/01 added a registry test: every query in app.Queries must have a read entry in command/policy.go's private policyCategories map, and nothing outside the package can add one. This task has to add the agent queries to app.Queries, but it doesn't own server/internal/command/. With the queries and without the entries, the gate goes red. With the entries, the workflow refuses the task for changing a path outside owns. Hiding the queries from app.Queries to get past the test would defeat what the test is for.
  - [ ] Add server/internal/command/ to agents/02's owns. The change is four entries in policyCategories: "agents.list", "agents.get", "agent_tokens.list" and "oauth_grants.list" (or only the first three, if oauth_grants.list waits for agents/10), all CategoryRead, like "capture_tokens.list" and "invites.list" already are. _(recommended, built)_
  - [ ] Leave the agent queries out of agents/02 and build them in agents/03, which owns server/internal/command/.
  - [ ] Make the policy table open to registration from feature packages, so features no longer edit command/. This is a change of its own inside server/internal/command/.
  - [ ] Other:

- [ ] **A18. May agents/04 add its three outreach queries (outreach.rules, outreach.verified_countries, outreach.eligibility) to the policy table in server/internal/command/policy.go? Or should those queries be built by a task that owns server/internal/command/? This is the same question as A17 (agents/02), here for agents/04.** — built (task agents/04 · not blocking: a technical choice of paths, settled by the agent on 2026-12-16, docs/decisions/2026-12-16-tasks-that-add-queries-own-the-agent-policy-table-server-int.md; server/internal/command/policy.go (policyCategories), server/internal/command/registry_test.go (TestPolicyTableCoversTheServer), docs/tasks/agents/04-outreach-rules-as-data.md (owns))
  agents/01's registry test fails when a query in app.Queries has no read entry in command/policy.go's private policyCategories map, and nothing outside the command package can add one. The brief asks for the outreach.* queries, but this task doesn't own server/internal/command/. Registering the queries without the entries turns the gate red. Adding the entries changes a path outside owns, so the workflow refuses the task. Leaving the queries out of app.Queries to get past the test would defeat what the test is for. The same will happen to every later step that adds a query (agents/06 insights, agents/07 and agents/08 analysis), so the answer should probably cover them all, as A17's option 3 would.
  - [ ] Add server/internal/command/ to agents/04's owns. The change is three read entries in policyCategories: "outreach.rules", "outreach.verified_countries" and "outreach.eligibility", all CategoryRead, like "invites.list". The outreach.* commands need permission outreach_rules, not data, so they stay out of the table, as the test requires. _(recommended, built)_
  - [ ] Build agents/04 without the three queries (rule tables, seeds, outreach_decide, facts, outreach.* commands, and the tests for them) and add the queries in agents/05, once server/internal/command/ is added to that task's owns.
  - [ ] Settle A17 with its option 3: open the policy table to registration from feature packages (a change of its own inside server/internal/command/, by a task that owns it). Then agents/02, agents/04 and later steps (agents/06, 07, 08) can add their own queries.
  - [ ] Other:

## Settled
