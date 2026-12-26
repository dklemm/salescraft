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
  - [x] One code, 422 invalid_rationale, for more than 2,000 characters, invalid UTF-8 or a control character other than a tab or a line break (added by the review loop on 2026-12-16), checked before anything runs _(recommended, built)_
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

- [ ] **A19. Which scopes can an agent's API token have?** — built (task agents/02 · server/internal/agent/tokens.go (normalScopes); migration 00023 CHECK on agent_tokens.scopes; docs/SPEC.md R-3.13.5 (marker #a19))
  The proposal names the two scopes but not their combinations. A token that runs commands but reads nothing is of no use to an agent.
  - [x] crm:read always, plus crm:write if it should run commands; a write-only token is refused with 422 _(recommended, built)_
  - [ ] Any non-empty subset of crm:read and crm:write, so a write-only token is possible
  - [ ] Other:

- [ ] **A20. What are the rate limits' bursts, and which error code does an agent over its limit get?** — built (task agents/02 · server/internal/agent/authenticator.go (CommandsPerMinute and the other rate constants); server/internal/app/agents.go (agentBearers); docs/SPEC.md R-3.13.6 (marker #a20))
  The proposal gives per-minute rates only and names rate_limited. The spec (R-3.9.2, §5.3) already answers too_many_attempts for a bearer token over its rate, and one code for one situation is simpler for clients.
  - [x] Commands 120 a minute with up to 30 at once; reads 600 a minute with up to 100 at once; 429 too_many_attempts, the code the spec already uses for a bearer token over its rate _(recommended, built)_
  - [ ] The same rates with bursts equal to the per-minute numbers, and a new code 429 rate_limited as the proposal wrote
  - [ ] Other:

- [ ] **A21. How does the token list identify a token?** — built (task agents/02 · server/internal/agent/tokens.go (AgentToken.TokenHint); docs/SPEC.md R-3.13.5 (marker #a21))
  The first 8 characters of crm_at_… are almost entirely the fixed prefix, so they would tell tokens apart by one random character only.
  - [x] tokenHint: its last 4 characters, as capture tokens do _(recommended, built)_
  - [ ] An 8-character prefix, as the proposal wrote
  - [ ] Other:

- [ ] **A22. What happens to a deactivated agent's tokens, and can it get new ones?** — built (task agents/02 · server/internal/agent/tokens.go (createToken), authenticator.go (Verify); docs/SPEC.md R-3.13.4 (marker #a22))
  The proposal says the tokens stop working at once but not whether reactivation restores them.
  - [x] It gets no new token (409 agent_deactivated); reactivating brings back its tokens that are neither revoked nor expired _(recommended, built)_
  - [ ] Deactivation revokes all its tokens for good, and reactivating needs new ones
  - [ ] Other:

- [ ] **A23. How long may an agent's description be?** — built (task agents/02 · server/internal/agent/agent.go (MaxDescription); docs/SPEC.md R-3.13.3 (marker #a23))
  The proposal names the field but gives no limit.
  - [x] Up to 1,000 characters, several lines allowed, no control characters _(recommended, built)_
  - [ ] Up to 2,000 characters, like a rationale
  - [ ] Other:

- [ ] **A24. Where does the agents' autonomy policy join the check chain?** — built (task agents/03 · server/internal/command/checks.go, server/internal/app/commands.go (NewLayer), server/cmd/crmd/main.go; docs/SPEC.md §3.12 (marker #a24))
  Putting it in DefaultChecks breaks TestAgentAndSystemActors (activity), TestAgentsDoNotLoosenOutreach (contact) and TestImportRefusals (csvimport), which are outside this task's paths; the brief allowed passing the chain in main.go as an alternative.
  - [x] In the chain of the layer crmd serves through: app.NewLayer applies command.PolicyChecks() and cmd/crmd/main.go uses it; DefaultChecks stays without the policy _(recommended, built)_
  - [ ] In command.DefaultChecks for every layer (the brief's first choice), giving the agents of the activity, contact and csvimport tests explicit overrides
  - [ ] Other:

- [ ] **A25. What is a Proposal's preview, and how does it get its business lines?** — built (task agents/03 · server/internal/command/propose.go (dryRun, proposalLines); docs/SPEC.md R-3.12.4 (marker #a25))
  The proposal leaves the mechanism open, most inputs (deal.move) name no line, and the feature packages are outside this task's paths.
  - [x] The command's handler run as the agent in a savepoint that is rolled back: its output (e.g. an update's changes, from and to) and the records it touches, stored when it is proposed; their lines join those the input names _(recommended, built)_
  - [ ] A command.Previewer that each feature command implements to name its record, otherwise the input shown as fields
  - [ ] Recomputed at read time by running the handler
  - [ ] Other:

- [ ] **A26. What may a rejection's reason be?** — built (task agents/03 · server/internal/proposal/proposal.go (RejectInput, MaxRejectReason); migration 00024 CHECK; docs/SPEC.md R-3.13.7 (marker #a26))
  The proposal says only that the reason is optional.
  - [x] Optional; when given, not blank and at most 1,000 characters _(recommended, built)_
  - [ ] Required
  - [ ] Optional with no length limit
  - [ ] Other:

- [ ] **A27. What does a person get when they read, approve or reject a proposal of a business line they may not work in?** — built (task agents/03 · server/internal/proposal/proposal.go (lockPending, visible), reader.go; docs/SPEC.md R-3.12.5 (marker #a27))
  The proposal says the person needs line access to every line the proposal names, without saying which refusal.
  - [x] 404 proposal_not_found: they never see it, as the list hides it _(recommended, built)_
  - [ ] 403 business_line_forbidden
  - [ ] Other:

- [ ] **A28. A proposed import.upload keeps the CSV content in proposals.input forever and serves it to everyone with data access, up to 200 files per page** — built (server/internal/command/propose.go:118)
  Review (security): R-3.12.4 and R-3.13.7 say the Proposal stores and shows 'its input'. For import.upload (propose by default for agents) that input is the base64 CSV, up to about 7 MiB. The proposals table is never deleted by the app role (migration 24: SELECT, INSERT and UPDATE of the decision columns only). So the file outlives the import's own rule (an upload past 7 days 'loses its file', R-3.9.x) and is out of erasure's reach (§3.15). GET /v1/proposals returns it raw to every person and agent with data access for those lines. A page can hold limit=200 such proposals, about 1.4 GB of JSON read from Postgres and sent in one response. The spec does not say what a Proposal does with an input whose command keeps it off the event log (EventArguments), and the two rules pull in opposite directions.
  - [x] Build the restrictive option: the propose path refuses commands whose input implements EventArguments (403 approval_required naming why). This can be loosened later by building the third option. _(recommended, built)_
  - [ ] Current: store and serve the full input, file content included
  - [ ] The propose path refuses a command whose input keeps its arguments off the event log (EventArguments, i.e. import.upload): 403 approval_required with a detail saying a person runs it or the policy sets it to auto; nothing is stored
  - [ ] Store the proposal but answer `input` in the API as the event would keep it (name, size, SHA-256), keeping the raw content only for the approved run, and clear it from proposals.input once the proposal is decided or expired
  - [ ] Other:
  <!-- review: {"file": "server/internal/command/propose.go", "lens": "security", "title": "A proposed import.upload keeps the CSV content in proposals.input forever and serves it to everyone with data access, up to 200 files per page", "unit": "server-core"} -->

- [ ] **A29. A person with no relationship of their own with the business line: which contact basis and status do the outreach rules use?** — built (task agents/04 · server/internal/outreach/outreach.go (personFacts); docs/SPEC.md R-3.14.2 (marker #a29))
  The proposal says 'from the Relationship of the person (else the organisation)' but does not say which organisation when a person has several.
  - [x] The relationships of all organisations they are linked to, each counted; the stricter outcome wins. With none, cold and prospect _(recommended, built)_
  - [ ] Only their main organisation's relationship
  - [ ] None: cold and prospect
  - [ ] Other:

- [ ] **A30. An organisation with no known country: do its web domains' TLDs give the country hint, as a person's email domains do?** — built (task agents/04 · server/internal/outreach/outreach.go (organisationFacts); server/internal/store/queries/outreach.sql (OutreachOrganisationDomainHints); docs/SPEC.md R-3.14.2 (marker #a30))
  §3.14 and the proposal name only email-address TLDs as the hint; organisations have web domains, not email addresses.
  - [x] Yes: its web domains' TLDs are the hint _(recommended, built)_
  - [ ] No: its jurisdiction is unknown, so it counts as unverified
  - [ ] Other:

- [ ] **A31. What is a workspace's own outreach rule?** — built (task agents/04 · server/internal/outreach/commands.go (AddRuleInput, addRule); migration 25 (outreach_workspace_rules, outreach_decide); docs/SPEC.md R-3.14.1 (marker #a31), R-3.14.6)
  A6 allows rules that only deny but does not say how they are named in refusals, what they cover, or whether a person may override them.
  - [x] An admin-chosen key (1–64 letters, digits and hyphens, unique among the workspace's and the CRM's rules whatever its case), countries (absent: every jurisdiction, an unknown one too), channels and bases (absent: every one), an optional explanation. Verifying a country never lifts it, and a person may override it with a reason _(recommended, built)_
  - [ ] The same, but no one may override it, like do-not-contact
  - [ ] A single channel per rule, as the proposal's table sketch has
  - [ ] Other:

- [ ] **A32. What happens when an admin verifies a country that is already verified?** — built (task agents/04 · server/internal/outreach/commands.go (verifyCountry, ErrCountryVerified); docs/SPEC.md R-3.14.6 (marker #a32))
  The proposal does not say.
  - [x] 409 outreach_country_verified: unverify it first to change its note _(recommended, built)_
  - [ ] The new note and verifier replace the old ones
  - [ ] Other:

- [ ] **A33. Who may read the outreach rules, the verified countries and a contact's eligibility, and how is a line the reader cannot access refused?** — built (task agents/04 · server/internal/outreach/reader.go; server/internal/app/outreach.go; docs/SPEC.md R-3.14.5 (marker #a33))
  §3.14 'Visible before acting' asks that agents see eligibility; the proposal names no permission for the queries.
  - [x] Everyone with permission data, agents too. Eligibility of a line the reader may not work in is 403 business_line_forbidden; a line not in the workspace is 404 business_line_not_found; none or both of person and organisation is 422 invalid_input _(recommended, built)_
  - [ ] The rules and verified countries for owners and admins only
  - [ ] 404 for a line the reader may not work in, so they cannot tell it exists
  - [ ] Other:

- [ ] **A34. May an admin verify DE, AT or CH, whose cold-email rule is permanent?** — built (task agents/04 · server/internal/outreach/commands.go (verifyCountry); docs/SPEC.md R-3.14.6 (marker #a34))
  The proposal's property 'verifying a country only lifts the unverified rule, never a permanent one' implies it is accepted; the UI (agents/12) could warn.
  - [x] Yes: it is accepted and lifts nothing permanent (only unverified-cold-email for that country) _(recommended, built)_
  - [ ] No: 422, so the admin is not misled into thinking cold email is now allowed
  - [ ] Other:

- [ ] **A35. AddRuleInput says only an absent list means 'every', but an empty list does too, so a client that clears its selection adds a rule that denies outreach everywhere** — built (api/openapi.yaml:323)
  Review (contracts): Neither the spec (R-3.14.1 says only 'absent: every ...') nor any decision says what an empty countries, channels or bases list on outreach.add_rule should do. Before this fix the server treated an empty list as 'every', which the contract did not say.
  - [x] Refuse an empty list with 422 invalid_input (minItems 1 plus a matching Validate check), so only leaving the list out means 'every' _(recommended, built)_
  - [ ] Accept an empty list as 'every' and document it as 'absent or empty: every ...'
  - [ ] Other:
  <!-- review: {"file": "api/openapi.yaml", "lens": "contracts", "title": "AddRuleInput says only an absent list means 'every', but an empty list does too, so a client that clears its selection adds a rule that denies outreach everywhere", "unit": "web"} -->

- [ ] **A36. Can agents/05 add server/internal/app/ to its owns (and probably server/internal/demo/)? Or should the crmd wiring move to a task that owns app?** — built (task agents/05 · not blocking: a technical choice of paths, settled by the agent on 2026-12-16, docs/decisions/2026-12-16-tasks-that-add-queries-own-the-agent-policy-table-server-int.md; docs/tasks/agents/05-outreach-enforcement.md (owns); server/internal/app/commands.go:107 (NewLayer), :520/:542/:628 (people.get, organisations.get, prospect_lists.members); server/internal/demo/seed.go:68)
  The core of this step is enforcement in the layer crmd serves people and agents through. That layer is built in server/internal/app/commands.go (app.NewLayer, used by MountCRM in cmd/crmd/main.go:151), outside this task's owns. The command package cannot import outreach, because outreach imports command. The brief also asks for eligibility in the person, organisation and prospect-list outputs, and the agents/04 note says this goes in app: the people.get, organisations.get and prospect_lists.members queries are defined in app/commands.go:520, 542 and 628, and contact must not import outreach. A drafts query would also have to be registered in app. Inside the current owns, the TxCheck can be built and tested, but crmd would keep running outreach commands unchecked. The workflow refuses the task if a path outside owns changes, so I stopped and changed nothing, as the builder rules require.
  - [ ] Add server/internal/app/ to agents/05's owns, and server/internal/demo/ if the demo seed logs cold outreach that the outreach check would now refuse. This is the same fix as docs/decisions/2026-12-16-tasks-that-add-queries-own-the-agent-policy-table-server-int.md for A17/A18. The app changes are small: add command.WithTxChecks(outreach.Enforce) to app.NewLayer; add the outreach field to the people.get, organisations.get and prospect_lists.members wrappers; register an outreach_drafts list query in outreachQueries; regenerate the spec. (recommended) _(recommended, built)_
  - [ ] Build agents/05 inside its current owns: the TxCheck, the problem fields, OutreachScoped on activity.create, drafts and their commands, and the acceptance tests on a layer the tests build. Leave the crmd wiring, the embedded eligibility and the drafts query to agents/09, which owns app and depends on agents/05. Until then crmd does not enforce the outreach rules.
  - [ ] Wire the check without app: the command registry collects in-transaction checks from the commands registered with it (a TxCheck provider on outreach.Commands()), and Basis, Status and the not-found errors move out of contact so contact can import outreach for the embedded eligibility. This adds a new pattern and a large refactor just to stay inside the paths.
  - [ ] Other:

- [ ] **A37. Who may post an insight?** — built (task agents/06 · server/internal/insight/insight.go (create, ErrAgentsOnly); docs/SPEC.md R-3.13.8 (marker #a37))
  The proposal calls insights agent analyses and gives the table a required agent_id, but insight.create has the data permission, which members also hold.
  - [x] Agents only; a person gets 403 forbidden and writes a note instead _(recommended, built)_
  - [ ] People too, with no agent (their suggestions would then need someone to run them as)
  - [ ] Other:

- [ ] **A38. When a person accepts an insight and one suggestion no longer runs (record gone, policy now denies it, line access narrowed), what happens?** — built (task agents/06 · server/internal/insight/insight.go (accept); docs/SPEC.md R-3.13.8 (marker #a38))
  The proposal says each suggestion becomes a pending proposal in one event, but not what happens if one fails.
  - [x] The whole acceptance is refused with that suggestion's error naming it, and nothing is written; the person can dismiss the insight _(recommended, built)_
  - [ ] The suggestions that still run become proposals and the others are reported as skipped
  - [ ] Other:

- [ ] **A39. May an agent suggest a command its own policy denies (for example deal.delete), so that a person's acceptance and approval would run it?** — built (task agents/06 · server/internal/insight/insight.go (checkSuggestion); docs/SPEC.md R-3.13.8 (marker #a39))
  Approval skips the policy (R-3.13.2), so allowing it would let an insight get around a deny.
  - [x] No: refused when posting and again when accepting (403 agent_policy_denied); suggestions under auto or propose both become proposals _(recommended, built)_
  - [ ] Yes: the person decides, as approving a proposal skips the policy
  - [ ] Other:

- [ ] **A40. Who reads insights, and how is another line's insight hidden?** — built (task agents/06 · server/internal/insight/reader.go, server/internal/app/insights.go; docs/SPEC.md R-3.13.8 (marker #a40))
  The proposal names the queries and a business line taken from the scope, but not the permission, and suggestions can reach other lines.
  - [x] Everyone with the data permission, agents too, seeing only insights whose lines (the scope's line plus the lines the suggestions' inputs name) they may all work in; another line's insight is 404 insight_not_found _(recommended, built)_
  - [ ] People only, with insights of shared records (people, organisations, the workspace) visible to all
  - [ ] Other:

- [ ] **A41. Should the in-transaction outreach check also refuse a suggestion when the insight is accepted, not only when the resulting proposal is approved?** — built (task agents/06 · server/internal/insight/insight.go (propose); docs/SPEC.md R-3.13.8 (marker #a41); docs/decisions/2026-12-16-accepting-an-insight-proposes-its-suggestions-through-comman.md)
  The proposal says an agent is never handed a proposal bound to fail on outreach. The layer's in-transaction checks are not reachable from policy.go, and there are none in crmd until agents/05 wires the outreach check.
  - [x] Only at approval: accepting runs the role, line, policy and validation checks and a preview, but not the layer's in-transaction checks _(recommended, built)_
  - [ ] At acceptance too, which needs a layer hook outside this task's paths (command/layer.go or command.go)
  - [ ] Other:

- [ ] **A42. An insight about a merged person or organisation (or a folded lead) keeps pointing at the deleted record. R-3.3.8 says every reference moves** — built (server/migrations/00026_insights.sql:17)
  Review (behaviour): Migration 26 stores insights.scope_id as a reference to a person, organisation, lead, deal, pipeline or line. The app role cannot update scope_id because the grant covers only status, decided_by, decided_at and version, and merge.sql does not touch insights. After person.merge folds person B into A, an insight scoped to B still names B, which is now deleted. GET /v1/insights?scopeType=person&scopeId=A does not list it, and the UI links to a deleted record. R-3.3.8 says 'every reference to the merged record moves to the survivor' and lists the moved kinds, but insights postdate that list. An insight is a point-in-time analysis, so arguably it should stay about the record it was written for. Neither the spec nor the decisions settle this. The signals case (inbound.md#a95) was settled by moving the reference.
  - [x] Move scope_id to the survivor on merge, as R-3.3.8 says for every reference and as was done for signals. Grant UPDATE (scope_id) on insights, add the update to the person, organisation and lead-fold merge queries, and add a store test for it. Mark the spec text as assumed. _(recommended, built)_
  - [ ] Leave scope_id on the merged (deleted) record as history (current behaviour)
  - [ ] Move scope_id to the survivor on person.merge, organisation.merge and lead folding: grant UPDATE (scope_id) to crm_app, add the UPDATEs to merge.sql and list the count in `moved`
  - [ ] Keep scope_id but let the scopeId filter resolve merged records to their survivor
  - [ ] Other:
  <!-- review: {"file": "server/migrations/00026_insights.sql", "lens": "behaviour", "title": "An insight about a merged person or organisation (or a folded lead) keeps pointing at the deleted record. R-3.3.8 says every reference moves", "unit": "server-store"} -->

- [ ] **A43. Is activity.create an outreach command (the proposal says 'activity.create with an outbound email, call or LinkedIn type')?** — built (task agents/05 · docs/SPEC.md §3.14 'The outreach hook'; server/internal/command/outreach.go (OutreachCommands))
  activity.create has no direction field and its input names no business line unless a deal or lead is linked, so its targets cannot come from the input alone. A done 'email' activity logged on a person stays unchecked.
  - [x] No: activity.create records no direction, and logging an outbound touch is touch.log (R-3.11.4), as §3.14 lists it _(recommended, built)_
  - [ ] Yes for a done activity of a channel type linked to a person or organisation, checked in the line of its deal or lead (none without one)
  - [ ] Add an optional direction to activity.create and check the outbound ones
  - [ ] Other:

- [ ] **A44. How does outreach_draft.mark_sent know its outreach targets?** — built (task agents/05 · server/internal/outreach/drafts.go (MarkSentInput, DraftTarget); docs/SPEC.md R-3.11.6)
  The OutreachScoped hook reads targets from the input alone, before anything is read.
  - [x] The input names the draft's businessLineId, channel and personId or organisationId as read; another is 409 outreach_draft_mismatch, as prospect_list.add_members names its list's line and channel _(recommended, built)_
  - [ ] A new layer hook resolves an input's targets from stored records inside the transaction
  - [ ] Other:

- [ ] **A45. What is an outreach draft's shape, and what does marking it sent log?** — built (task agents/05 · migration 00027_outreach_drafts.sql; server/internal/outreach/drafts.go; docs/SPEC.md R-3.11.6)
  Q9 says drafts live 'on the person and the prospect list' but gives no fields or limits. touch.log reaches organisations too.
  - [x] Exactly one of a person and an organisation; an optional prospect list that has them; a subject of one line up to 200 characters (optional); a body of 1–10,000 characters; the touch's summary is the subject, a blank line and the body, and the draft's list member moves to contacted as with touch.log _(recommended, built)_
  - [ ] Person only, no list; body up to 2,000 characters like a touch summary
  - [ ] Other:

- [ ] **A46. Who may discard a draft or mark it sent, and with which agent policy?** — built (task agents/05 · server/internal/outreach/drafts.go (mark_sent PeopleOnly); server/internal/command/layer.go (authorise); server/internal/command/policy.go)
  The proposal lists discard and mark_sent after '(people; …)' without saying whether it covers both.
  - [x] Marking sent is people only (403 forbidden for an agent, which sends nothing; policy category activity). Discarding is open to anyone with data access, agents too (category enrich, auto), as is creating (enrich, auto) _(recommended, built)_
  - [ ] Both people only
  - [ ] Discarding is 'other' (propose) for agents
  - [ ] Other:

- [ ] **A47. How is a command that reaches several targets refused, and what does the outreach_denied body carry?** — built (task agents/05 · server/internal/outreach/enforce.go; server/internal/command/outreach.go (OutreachDenied); docs/SPEC.md R-3.14.7)
  The proposal names rule, reason, channel and country only. prospect_list.add_members takes up to 500 people and organisations.
  - [x] Refused as a whole at the first denied target. The body adds rule, rules (every denying rule), reason (= detail), channel, country, overridable, businessLineId and personId or organisationId. One override covers every target _(recommended, built)_
  - [ ] Refuse listing every denied target
  - [ ] Add the allowed targets and report the denied ones
  - [ ] Other:

- [ ] **A48. Where is eligibility embedded, and how?** — built (task agents/05 · server/internal/app/commands.go (PersonDetail, OrganisationDetail, ProspectListMemberWithOutreach); docs/SPEC.md R-3.14.5)
  The proposal asks for a field outreach in those outputs without saying which lines or channels. The field is optional so the web app's existing fixtures still typecheck.
  - [x] people.get and organisations.get answer outreach: per business line the reader may work in (not archived), by name, every channel. Each prospect_lists.members member answers outreach for the list's line on the list's channel. The field is optional and absent for a deleted record _(recommended, built)_
  - [ ] Only the lines the record has a relationship with
  - [ ] Every channel for list members too
  - [ ] Other:

- [ ] **A49. What does an outreach command get for a deleted or unknown target?** — built (task agents/05 · server/internal/outreach/enforce.go (liveTarget); docs/SPEC.md R-3.14.7)
  Skipping a target the check cannot find would leave a short window where a person restored meanwhile is reached unchecked.
  - [x] The check locks the target first and answers as the command would (409 person_deleted, 404 person_not_found, …) before the rules decide; other refusals of the handler (list not found, line archived) come after an outreach denial _(recommended, built)_
  - [ ] Skip such a target in the check and let the handler refuse it
  - [ ] Other:

- [ ] **A50. A draft whose list was archived, or whose member was removed, can never be marked sent, though the person already sent it** — built (server/internal/outreach/drafts.go:339)
  Review (behaviour): markSent passes the draft's ListID to prospect.LogTouchIn. That calls memberOf, which uses lockList(..., true) and LockProspectListMemberOf. Suppose that between drafting and sending, someone archives the list, removes the member, or merges the person into a survivor that is not on the list. mark_sent then always fails with the list's refusal, and the draft can never become sent. The person has already sent the message from their own mail, so the CRM has no record of an outreach that happened unless they find the workaround. R-3.11.6 says mark_sent logs the touch with the draft's list and moves its member. It does not say what happens when the list or the member is no longer there.
  - [x] Build option 2: the touch is what matters once the message has gone out, so log it without the list and record the decision as an assumption in docs/assumptions/agents.md. Add a test that archives the list between create and mark_sent. _(recommended, built)_
  - [ ] Current: mark_sent fails with the list's refusal (409 prospect_list_archived, 404 prospect_list_member_not_found, 422 prospect_list_other_line). The draft stays open, and the person must discard it and log the touch by hand with touch.log.
  - [ ] Log the touch without the list when the list is no longer in use or no longer has the member. Mark the draft sent and leave the member unchanged; the answer's touch has no member.
  - [ ] Refuse as now, but let the input set a flag (e.g. withoutList) so the person can mark it sent anyway.
  - [ ] Other:
  <!-- review: {"file": "server/internal/outreach/drafts.go", "lens": "behaviour", "title": "A draft whose list was archived, or whose member was removed, can never be marked sent, though the person already sent it", "unit": "server-agents"} -->

- [ ] **A51. When does a deal's stay in a stage end, and what counts as a stay, for stage_durations?** — built (task agents/07 · docs/SPEC.md R-3.13.9 (marker #a51); server/internal/store/queries/analysis.sql (AnalysisStageStays); server/internal/analysis/durations.go)
  The spec says only 'time spent in each stage'. A deal keeps a single won_at/lost_at, like the reports' 'counts once, at its latest close' answer (reports Q4).
  - [x] A stay starts when the deal enters the stage and ends when it enters another stage or, for its last stay, at its latest win or loss. Time spent closed before a reopen counts inside the stay. Each visit to a stage is its own stay. Only stays that ended in the period count, and only for deals now in the pipeline and not deleted (built) _(recommended, built)_
  - [ ] Only a stage move ends a stay; winning or losing doesn't
  - [ ] Read closes and reopens from the event log, so time spent closed is left out
  - [ ] Other:

- [ ] **A52. What does stage_durations take as input, and how are the median and 75th percentile computed?** — built (task agents/07 · docs/SPEC.md R-3.13.9 (marker #a52); server/internal/analysis/durations.go)
  The proposal says '(pipeline, period): per stage, median and p75 days spent' and gives no percentile method or rounding.
  - [x] One pipeline (required), an optional owner, and the reports' period (from, to, tz; neither means this quarter). Both figures interpolate linearly between the two nearest values (as Postgres's percentile_cont), in 24-hour days rounded half to even to 1 place, as decimal strings; null when there are no stays (built) _(recommended, built)_
  - [ ] Pipeline optional, answering every pipeline's stages
  - [ ] Nearest-rank percentiles
  - [ ] Other:

- [ ] **A53. What counts as touching a customer relationship, so it isn't dormant?** — built (task agents/07 · docs/SPEC.md R-3.13.9 (marker #a53); server/internal/store/queries/analysis.sql (AnalysisDormantCustomers))
  The proposal says 'no activity or deal change for N days (default 180)' without saying which activities or changes.
  - [x] The relationship being created; an activity (not deleted) on its person or organisation, or on their deals in the relationship's line, being created or done; one of those deals being created, changing stage, being touched, won or lost. Notes don't count. Idle days are calendar days in the caller's time zone; the pipeline filter narrows only the deal lists (built) _(recommended, built)_
  - [ ] Count notes too
  - [ ] Count only activities that were completed
  - [ ] Other:

- [ ] **A54. How big can the stale_records lists get?** — built (task agents/07 · docs/SPEC.md R-3.13.9 (marker #a54); server/internal/analysis/stale.go)
  The proposal doesn't say. The spec sizes a whole workspace at 5,000 open deals.
  - [x] Each list holds at most limit records (1–500, default 100), with a flag saying more were left out; the deal lists are read from the 10,000 open deals untouched longest (built) _(recommended, built)_
  - [ ] No limit
  - [ ] A fixed 100, like Today
  - [ ] Other:

- [ ] **A55. What does history return, and what happens for a record the caller can't see?** — built (task agents/07 · docs/SPEC.md R-3.13.9 (marker #a55); server/internal/analysis/history.go)
  The proposal leaves arguments out of the query views because they can hold what a person typed, and gives no shape for history.
  - [x] The command, time, actor (with a user's name), who approved it, the fields it changed and the records it named (people and organisations with names), never the arguments. The time window is since/until as RFC 3339 instants; giving neither a record nor a window reads the whole log, paged. A hidden or unknown record gets an empty history, not a 404 (built) _(recommended, built)_
  - [ ] Include the command's arguments
  - [ ] Answer 404 for a hidden or unknown record, as the timeline does
  - [ ] Other:

- [ ] **A56. Who may read the event log through history?** — built (task agents/07 · docs/SPEC.md R-3.13.9 (marker #a56); server/internal/analysis/analysis.go (read))
  The proposal says 'line-scoped like every reader'. Who may see other people's admin events is a permissions question, so it's Wille's call.
  - [x] Everyone with the data permission (every member and agent) reads every event they can see by line, whoever ran it, including settings and admin commands (built) _(recommended, built)_
  - [ ] Owners and admins only
  - [ ] Members and agents see only events of data commands
  - [ ] Other:

- [ ] **A57. agents/08 needs a new database role, crm_query, but nothing inside its paths can create it. May the task also own server/internal/testutil/ and deploy/ (compose.yml db-init and README) so those can create the role, or should it be built some other way?** — built (task agents/08 · not blocking: a technical choice of paths, settled by the agent on 2026-12-16, docs/decisions/2026-12-16-tasks-that-add-queries-own-the-agent-policy-table-server-int.md; server/migrations/ (new migration 28), server/internal/testutil/postgres.go (createRoles/ensureRole, line ~340), deploy/compose.yml (db-init, lines 61-71))
  Proposal §3.6 (D12) puts the query tool on a role crm_query, granted to crm_app WITH INHERIT FALSE, SET TRUE. Roles belong to the whole Postgres cluster, and in both the deployment (deploy/compose.yml db-init) and the test harness (server/internal/testutil/postgres.go createRoles) the migration owner is NOCREATEROLE, a choice two decisions made on purpose. So no migration, and no code under server/internal/store or server/internal/analysis, can create crm_query. The role has to come from db-init and testutil, which are outside this task's owns. The workflow refuses a task that changes paths outside owns, so I stopped and changed nothing, as A36 (agents/05) did.
  - [ ] Add server/internal/testutil/ and deploy/ to agents/08's owns (recommended; same fix as A17, A18 and A36 in docs/decisions/2026-12-16-tasks-that-add-queries-own-the-agent-policy-table-server-int.md). db-init and testutil's createRoles create crm_query (NOLOGIN NOSUPERUSER NOBYPASSRLS) once per cluster, and run GRANT crm_query TO crm_app WITH INHERIT FALSE, SET TRUE. Migration 28 refuses to run when crm_query is missing or unsafe, as migration 1 does for crm_app. Then it creates the analytics schema and views, grants USAGE and SELECT to crm_query only, and revokes set_config, the session advisory-lock functions, pg_notify and the like from PUBLIC. deploy/README gets one line about the third role. _(recommended, built)_
  - [ ] Give crm_owner CREATEROLE so migration 28 can create crm_query itself. This goes against docs/decisions/2026-12-14-database-roles-and-the-rls-convention-crm-app-created-by-the.md and ...-database-roles-created-by-a-one-shot-db-init-compose-service.md, which turned down CREATEROLE for the owner on purpose. It would still need deploy/compose.yml changed, because that sets NOCREATEROLE.
  - [ ] Drop the separate role. The query would run as crm_app with search_path = analytics. crm_app can still read public.sessions, agent_tokens and raw event arguments by naming the schema, which is exactly what proposal §4 turned down. Not safe.
  - [ ] Build agents/08 in its current paths with a migration that skips the role and grants when crm_query is missing. The query tool would then answer 503 everywhere, in tests and production alike, until a later task adds the role. The acceptance tests (query_test, query_security_test, role_test) could not pass.
  - [ ] Other:

- [ ] **A58. How does a REST caller send the query tool its SQL: in the query string of a GET, or in the body of a POST as the proposal wrote?** — built (task agents/08 · server/internal/app/analysis.go (query definition); api/openapi.yaml /v1/analysis/query; docs/SPEC.md R-3.13.10 (marker #a58))
  httpapi.DefineQuery serves GET with path and query parameters only, and httpapi is outside this task's paths. The policy table's registry test requires the tool to be one of app.Queries. URL queries are already redacted in spans (telemetry/redact.go) and the Caddy block logs nothing. MCP (agents/09) passes JSON arguments either way.
  - [x] GET /v1/analysis/query?sql=…&param=…&param=…, an ordinary query like the other analysis tools (built) _(recommended, built)_
  - [ ] POST /v1/analysis/query with a JSON body {sql, params}: needs server/internal/httpapi to accept queries with a body, a change a task owning httpapi would make
  - [ ] Other:

- [ ] **A59. Who takes set_config, the advisory locks, pg_notify and setseed away from the query role, given that only a superuser can revoke them?** — built (task agents/08 · server/internal/store/analytics.go (SessionFunctionsSQL); server/migrations/00028_analytics.sql (app_query_role_problem); deploy/compose.yml db-init; docs/SPEC.md §4.4 'The query role' (marker #a59))
  A57 said migration 28 would revoke them, but the functions belong to the bootstrap superuser. A self-hoster who does not use the Compose file must run this SQL as a superuser before upgrading, or the upgrade's migration stops with a message.
  - [x] The deployment's superuser: deploy/compose.yml db-init runs store.SessionFunctionsSQL in the crm database at every start, and so does testutil. Migration 28 refuses a database where crm_query may still call one, naming db-init. The query tool checks again before every query and answers 500 (logged once) if not (built) _(recommended, built)_
  - [ ] Only the run-time check: migrate anyway, and the query tool answers 500 until the database is prepared
  - [ ] Give the migration owner superuser so migration 28 can revoke them itself (turned down by the 2026-12-14 role decisions)
  - [ ] Other:

- [ ] **A60. What are the query tool's input limits, and how are parameters typed?** — built (task agents/08 · server/internal/analysis/query.go (QueryMaxSQL, QueryMaxParams, QueryMaxParam, checkQueryInput); docs/SPEC.md R-3.13.10 (marker #a60))
  The proposal gives sql and params but no limits. A GET query string carries strings only, and Postgres reads text parameters as whatever type the SQL needs (a uuid, a number, a date).
  - [x] SQL at most 20,000 characters, trailing semicolons dropped. At most 100 parameters ($1…), each at most 10,000 characters, sent as text that Postgres types from the SQL. No NULL parameter (write NULL in the SQL). A NUL or invalid UTF-8 is 422 invalid_input, as is a parameter count different from what the SQL takes (built) _(recommended, built)_
  - [ ] Typed JSON parameters (numbers, booleans, null) with explicit casts required in the SQL
  - [ ] Other:

- [ ] **A61. What does the query tool answer?** — built (task agents/08 · server/internal/analysis/query.go (QueryResult, runQuery); docs/SPEC.md R-3.13.10 (marker #a61))
  The proposal gives the limits but not the shape. bigint and numeric arrive as exact JSON number text; a client parsing them as float64 would lose precision only beyond 2^53 minor units.
  - [x] {columns: [{name, type}], rows, truncated}. Each row is an array of the columns' values as JSON, as row_to_json writes them: integers and numerics as JSON numbers, timestamps and uuids as strings, arrays as arrays, json columns as they are. At most 1,000 rows and 1 MiB of the rows' JSON, the first ones; truncated is set exactly when rows were left out (built) _(recommended, built)_
  - [ ] Rows as objects keyed by column name (loses duplicate column names and order)
  - [ ] All values as Postgres text strings, with the types beside them
  - [ ] Other:

- [ ] **A62. What do the analytics views show beyond the proposal's list of views?** — built (task agents/08 · server/migrations/00028_analytics.sql (the views and their comments); docs/SPEC.md R-3.13.10 (marker #a62))
  The proposal names the views and says events carries no arguments; which columns and rows each shows was open. Including deleted records lets agents analyse history; leaving out emails and phones keeps contact details to the per-record queries.
  - [x] Deleted, merged and archived records are included, with the columns that say so. People and organisations (which belong to no line) every reader sees. Activities and notes of no line every reader sees. Signals are scoped by their product's line. events shows command, actor, approver, entities, occurred_at and the event's lines, never arguments or result. proposals and insights show only those whose lines the reader may all see, with a pending Proposal past expires_at read as 'expired'. Leads include attribution and consent. No views of members, users, email addresses, phones or domains (built) _(recommended, built)_
  - [ ] Only records in use (no deleted, merged or archived rows)
  - [ ] Add views of members and of people's email addresses and phones
  - [ ] Other:

- [ ] **A63. What shape does the outreach_eligibility view have?** — built (task agents/08 · server/migrations/00028_analytics.sql (analytics.outreach_eligibility, app_outreach_rules); server/internal/analysis/eligibility_test.go; docs/SPEC.md R-3.13.10 (marker #a63))
  The proposal says 'person × line × channel, from outreach_decide'. The facts are collected in SQL as outreach.Collect does in Go, pinned together by a property test. Reading the whole view decides every person in every line, so the description tells callers to filter by person_id.
  - [x] One row per person in use × line in use (not archived) the reader may see × channel (email, phone, linkedin, sms), with allowed, rules (the denying rule keys, in outreach_decide's order), countries and country_source (record, email_domain, unknown). People only, not organisations (built) _(recommended, built)_
  - [ ] Organisations too, as a second kind of subject
  - [ ] Only lines and channels the caller filters on, as a function rather than a view
  - [ ] Other:

- [ ] **A64. How many queries may run at once, and how long may a query's request be?** — built (task agents/08 · server/internal/analysis/query.go (querySlots, QueryMaxEncoded); server/internal/store/store.go (DefaultMaxConns); docs/SPEC.md R-3.13.10 (marker #a64))
  The proposal bounds each query (timeout, rows) but not how many run at once, how long a GET's query string may be, or how big the connection pool is; the review loop found the query tool could take every connection and that a long query string was refused by the HTTP server before the tool.
  - [x] A quarter of the pool (default 16 connections unless pool_max_conns is set) for queries at once, half of that per workspace; a query that finds no slot within 250 ms is 429 too_many_attempts (metric outcome busy). SQL and parameters at most 262,144 bytes percent-encoded (422 invalid_input), within a 1 MiB request head _(recommended, built)_
  - [ ] No concurrency limit: queries wait for a pool connection
  - [ ] Other:

- [ ] **A65. E9: one agent's query tool calls can take every pooled connection and stall all tenants** — built (server/internal/analysis/query.go:144)
  Review (performance): The spec does not say how many query-tool runs may happen at once, how big the pool is, or what a caller gets when the limit is reached.
  - [x] Each workspace gets half of those, at least 1. A query with no free slot is refused with 429 too_many_attempts (outcome label 'busy'). It is refused at once when its workspace's share is used up, or after waiting 250 ms for a server slot. store.Open sizes the pool at 16 connections unless pool_max_conns is set. The query tool runs on at most a quarter of the pool's connections across the whole server (at least 1). _(recommended, built)_
  - [ ] Run the query tool on its own small pool instead
  - [ ] No limit (current behaviour)
  - [ ] Other:
  <!-- review: {"file": "server/internal/analysis/query.go", "lens": "performance", "title": "E9: one agent's query tool calls can take every pooled connection and stall all tenants", "unit": "server-agents"} -->

- [ ] **A66. The query tool advertises parameter limits that a GET request line cannot carry: valid requests within them get a bare 431, not problem+json** — built (server/internal/app/analysis.go:88)
  Review (contracts): R-3.13.10 sets limits per item only. Taken together, those limits do not fit in the request line of a GET (Go's 1 MiB limit on a request's head).
  - [x] Cap the SQL and parameters together at 262,144 bytes percent-encoded, refuse anything larger with 422 invalid_input, and publish the cap in the param doc. MaxHeaderBytes is pinned to 1 MiB. _(recommended, built)_
  - [ ] Lower QueryMaxParam
  - [ ] Move the query to POST with a JSON body (A58 alternative)
  - [ ] Other:
  <!-- review: {"file": "server/internal/app/analysis.go", "lens": "contracts", "title": "The query tool advertises parameter limits that a GET request line cannot carry: valid requests within them get a bare 431, not problem+json", "unit": "server-core"} -->

- [ ] **A67. What arguments does a command tool take?** — built (task agents/09 · server/internal/mcp/catalogue.go (commandTool), server/internal/mcp/call.go (commandRequest); docs/SPEC.md R-3.13.11 (marker #a67))
  The proposal names the extra arguments but not where the input goes. Top level is simpler for agents. Startup fails if an input ever has a field with one of these three names.
  - [x] The input's fields at the top level, plus idempotencyKey, ifMatch (a whole number, only where the command takes If-Match) and rationale (only where an agent's run may become a Proposal) _(recommended, built)_
  - [ ] The input nested under an `input` argument, with idempotencyKey, ifMatch and rationale beside it
  - [ ] Other:

- [ ] **A68. Do MCP requests themselves count against a rate limit?** — built (task agents/09 · server/internal/app/mcp.go (Authenticate's Bearer Rate); docs/SPEC.md R-3.13.11 (marker #a68))
  Without a limit of its own, an agent could send unlimited tools/list requests, each of which looks up its token in the database. Commands stay at 120 a minute either way.
  - [x] Yes: each MCP request (tools/list, tools/call, ...) counts against a per-agent bucket of its own at the reads' rate (600 a minute, up to 100 at once), besides the REST buckets of R-3.13.6 that its tool calls count against _(recommended, built)_
  - [ ] No: only the REST buckets the tool calls count against
  - [ ] Other:

- [ ] **A69. What does a tool's error result carry?** — built (task agents/09 · server/internal/mcp/call.go (problem, refused, errorResult); docs/SPEC.md R-3.13.11 (marker #a69))
  The tools' output schemas describe successful answers, and clients may check structured content against them, so errors are text only.
  - [x] isError with no structuredContent; the text holds the REST problem body (code, detail, traceId, outreach fields, validation errors with locations rewritten to arguments.<name>) plus retryAfter in seconds when REST sent Retry-After _(recommended, built)_
  - [ ] The same, plus the problem as structuredContent
  - [ ] Other:

- [ ] **A70. Does a read-only token's tools/list leave out the command tools?** — built (task agents/09 · server/internal/mcp/mcp.go (ToolsFor); docs/SPEC.md R-3.13.11 (marker #a70))
  The authenticated agent does not carry its token's scopes, and the agent package is outside this task's paths. Hiding them would need the scopes added there.
  - [x] No: the list follows the §2 denylist and the agent's policy only; a read-only token lists command tools and gets 403 insufficient_scope when it calls one _(recommended, built)_
  - [ ] Yes: hide command tools from a token without crm:write
  - [ ] Other:

- [ ] **A71. agents/10 has to add two queries, oauth_requests.get (what the consent page shows) and oauth_grants.list (the connected clients in proposal §3.2, needed by agents/11, which owns no server paths). Can its owns be widened to server/internal/command/policy.go so it can add their read entries, as decision 2026-12-16 'Tasks that add queries own the agent policy table' already says it should?** — built (task agents/10 · not blocking: a technical choice of paths, settled by the agent on 2026-12-16, docs/decisions/2026-12-16-tasks-that-add-queries-own-the-agent-policy-table-server-int.md; docs/tasks/agents/10-oauth-2-1.md (owns); server/internal/command/policy.go (policyCategories); server/internal/command/registry_test.go:190 (TestPolicyTableCoversTheServer); server/internal/mcp/parity_test.go (TestParityWithTheContract))
  Two tests fail if the consent page's read is added without touching a file this task doesn't own. TestPolicyTableCoversTheServer fails on any query in app.Queries that has no entry in command/policy.go. The MCP parity test fails on any operation in api/openapi.yaml that is neither a tool nor in mcp's exclusion list. The web app may only use the generated client, so the read has to be in the OpenAPI document. This is the same paths question as agents#a17, #a18, #a36 and #a57, which were settled by widening owns. It is not a product question.
  - [ ] Widen agents/10's owns to server/internal/command/policy.go, as the 2026-12-16 decision says. The task then adds oauth_requests.get (GET /v1/oauth/requests/{id}, permission agents: the client's name as the client gave it, how it registered, the redirect host and the scopes) and oauth_grants.list (GET /v1/agents/{id}/oauth-grants, permission agents), each with a CategoryRead entry. Recommended: it applies the rule already decided, and both become MCP tools that no agent can list, like agents.list. _(recommended, built)_
  - [ ] Widen agents/10's owns to server/internal/mcp/catalogue.go instead. The consent read becomes a sign-in-style route outside app.Queries, listed in mcp's excludedOperations like auth.me. oauth_grants.list moves to a new task that owns server/internal/command/.
  - [ ] Split the consent read and oauth_grants.list into a new task that owns server/internal/command/, and build the rest of agents/10 (metadata, CIMD/DCR, authorize, token, revoke, WWW-Authenticate) first. The consent page and its tests (Connect.test.tsx, e2e/oauth.spec.ts) wait for that task.
  - [ ] Other:

- [ ] **A72. How much of a proposed input does the list show in place of the input?** — built (task agents/13 · server/internal/proposal/summary.go (Summarize, SummaryMaxString, SummaryMaxItems); docs/SPEC.md R-3.13.7 (marker #a72); api/openapi.yaml ListedProposal)
  The brief says "a size and a summary" without defining the summary. The limits are visible to users and agents and can be changed later. The spec marker cites agents#a72, which assumes that is the next free number; the workflow should check it when it adds the item.
  - [x] The input's size in bytes of compact JSON (`inputBytes`) and the input with every string cut to 200 characters and every array to 20 items, all object keys kept (`inputSummary`) _(recommended, built)_
  - [ ] Only the size, with no summary
  - [ ] The input as the command's own event would keep it (its EventArguments), then shortened
  - [ ] Other limits, e.g. 100 characters and 10 items
  - [ ] Other:

- [ ] **A73. Should the list also shorten each proposal's preview (the command's answer, e.g. a whole note), or show it whole?** — built (task agents/13 · server/internal/proposal/summary.go (ListedProposal.Preview))
  A preview can echo a long input, for example a 50,000-character note body. The new list test leaves the preview out of its size check for this reason.
  - [x] Show the preview whole, as before (the brief names only the input) _(recommended, built)_
  - [ ] Shorten the preview's result in the list the same way as the input
  - [ ] Other:

- [ ] **A74. What does an authorize request ask for when scope is absent, and what happens to unknown scopes?** — built (task agents/10 · server/internal/oauth/commands.go (normalScopes); docs/SPEC.md R-3.13.14 (marker #a74))
  MCP clients often send no scope or add their own (offline_access). The proposal names the two scopes but not the defaults.
  - [x] Absent means crm:read and crm:write; crm:write implies crm:read; unknown values are ignored, and only a scope with nothing but unknown values is invalid_scope _(recommended, built)_
  - [ ] Absent means crm:read only
  - [ ] Unknown values are refused with invalid_scope
  - [ ] Other:

- [ ] **A75. What is the resource when an authorize request has none, and where is an OAuth access token valid?** — built (task agents/10 · server/internal/oauth/server.go (authorize), authenticator.go (AtResource); docs/SPEC.md R-3.13.14, R-3.13.15 (marker #a75))
  The proposal sets the audience to /mcp but does not say whether RFC 8707 resource is required.
  - [x] Absent means this workspace's /mcp; the token is valid only at /mcp, not on the REST API _(recommended, built)_
  - [ ] Require the resource parameter
  - [ ] The token is also valid on REST
  - [ ] Other:

- [ ] **A76. Which redirect URIs may a client use?** — built (task agents/10 · server/internal/oauth/redirect.go; docs/SPEC.md R-3.13.13 (marker #a76))
  Desktop and CLI MCP clients use loopback ports and app schemes (cursor://). The proposal only says 'exact match'.
  - [x] https; http only on loopback, matched on any port (RFC 8252); private-use app schemes except javascript:, data:, file: and the like; no fragment or userinfo; at most 2048 characters; anything else matched exactly _(recommended, built)_
  - [ ] https only
  - [ ] https plus localhost on the registered port only
  - [ ] Other:

- [ ] **A77. Where do authorize errors go when they cannot be sent back to the client safely (bad client, bad redirect_uri, a repeated parameter)?** — built (task agents/10 · server/internal/oauth/server.go (authorize, toConsent); web/src/features/connect/Connect.tsx; docs/SPEC.md R-3.13.14 (marker #a77))
  The proposal says 'render a plain error page'. The SPA page gives that message in all 12 locales with no server-side templates.
  - [x] To the consent page as /connect#error=<code>, which shows a localized message _(recommended, built)_
  - [ ] A plain server-rendered error page
  - [ ] A JSON error
  - [ ] Other:

- [ ] **A78. What does /oauth/revoke revoke?** — built (task agents/10 · server/internal/oauth/server.go (revoke), own.go (oauth.token_revoke); docs/SPEC.md R-3.13.15 (marker #a78))
  RFC 7009 allows either. Revoking the grant matches 'disconnect'.
  - [x] Any token of the client (access or refresh) revokes its whole grant; a token of another client is silently ignored, and the answer is always 200 _(recommended, built)_
  - [ ] Revoke only the presented token
  - [ ] Answer an error for a token of another client
  - [ ] Other:

- [ ] **A79. What are the rate limits per client address on the OAuth endpoints?** — built (task agents/10 · server/internal/oauth/server.go (RegisterPerIP, AuthorizePerIP, TokenPerIP); docs/SPEC.md R-3.13.16 (marker #a79))
  The proposal says registration is 'rate-limited per address' without numbers.
  - [x] Registration 20 per hour; authorize 60 per 10 minutes; token and revoke 300 per 10 minutes; 429 too_many_attempts with Retry-After _(recommended, built)_
  - [ ] Lower limits
  - [ ] Only registration is limited
  - [ ] Other:

- [ ] **A80. How is a client's name shown when it gave none, or gave a hostile one?** — built (task agents/10 · server/internal/oauth/cimd.go (clientName); docs/SPEC.md R-3.13.13 (marker #a80))
  The consent page always marks the name as given by the app.
  - [x] Control characters and invalid UTF-8 are dropped, the name is cut to 200 characters, and a nameless client is named after its redirect host (registered) or its document's host _(recommended, built)_
  - [ ] Refuse clients without a name
  - [ ] Show the client_id
  - [ ] Other:

- [ ] **A81. Which lines and name does a new agent made on the consent page get?** — built (task agents/10 · web/src/features/connect/Connect.tsx, consent.ts (defaultAgentName); docs/SPEC.md R-5.1.22 (marker #a81))
  The proposal names the agent pattern ('Claude Desktop – Wille') but not the new agent's access; its policy still applies.
  - [x] Every business line (allLines), named '<client> – <person>' cut to 100 characters, editable before approving _(recommended, built)_
  - [ ] Ask for lines on the consent page
  - [ ] No lines until an admin sets them
  - [ ] Other:

- [ ] **A82. Which metadata URL does /mcp's 401 challenge point at?** — built (task agents/10 · server/internal/oauth/server.go (ResourceMetadataURL, ChallengeHeader); docs/SPEC.md R-3.13.12 (marker #a82))
  The resource is <origin>/mcp, so RFC 9728 puts its metadata at the suffixed path. The proposal listed both paths.
  - [x] The path-suffixed /.well-known/oauth-protected-resource/mcp (RFC 9728 §3.1); both it and the root document are served _(recommended, built)_
  - [ ] The root /.well-known/oauth-protected-resource
  - [ ] Other:

- [ ] **A83. What format do the OAuth endpoints answer errors in?** — built (task agents/10 · server/internal/oauth/server.go (oauthError); docs/SPEC.md R-3.13.16, §5.3 (marker #a83))
  OAuth clients parse RFC 6749 errors. CLAUDE.md says HTTP errors use problem+json, so this is an exception for /oauth/*.
  - [x] RFC 6749 JSON {error, error_description, traceId} with Cache-Control no-store _(recommended, built)_
  - [ ] problem+json like the rest of the API
  - [ ] Other:

- [ ] **A84. How does a signed-out person get back to the consent page after sign-in?** — built (task agents/10 · web/src/app/returnTo.ts, web/src/app/App.tsx; docs/SPEC.md R-5.1.22 (marker #a84))
  The proposal says 'not signed in → sign-in, then back'. features/auth (Login) is outside this task's paths, so the return happens in App.
  - [x] The app remembers only /connect with its own fragment in sessionStorage for 10 minutes, read once, and returns there when sign-in lands on / _(recommended, built)_
  - [ ] Add a next= parameter to /login
  - [ ] No return; the person retries from the client
  - [ ] Other:

- [ ] **A85. How long are client metadata documents cached, and when are registered clients removed?** — built (task agents/10 · server/internal/oauth/cimd.go (Fetcher), own.go (oauth_client.register); docs/SPEC.md R-3.13.13 (marker #a85))
  The proposal gives 24 h for both but not where the cache lives or when the cleanup runs.
  - [x] Documents read are cached 24 h in crmd's memory and refusals are not cached; a registered client never used within 24 h is deleted on the next registration _(recommended, built)_
  - [ ] Cache in Postgres
  - [ ] Keep unused registered clients
  - [ ] Other:

- [ ] **A86. Is the consent page inside the app shell or a standalone page like sign-in?** — built (task agents/10 · web/src/features/connect/routes.tsx; docs/SPEC.md R-5.1.22 (marker #a86))
  The proposal does not say. A standalone page would need changes to App's public pages and shared layout; either can be changed later.
  - [x] Inside the shell, as a normal route (features/connect/routes.tsx) _(recommended, built)_
  - [ ] Standalone, centred card like sign-in
  - [ ] Other:

- [ ] **A87. A refresh asking for a narrower scope still gets the grant's wider tokens** — built (server/internal/oauth/server.go:627)
  Review (behaviour): R-3.13.15 allows a refresh 'optionally with a scope no wider than the grant's' but does not say whether a narrower scope takes effect. In refresh(), a client on a crm:read crm:write grant that asks scope=crm:read passes the check, but gets tokens that act with both scopes, and the answer's scope says 'crm:read crm:write'. RFC 6749 §6 lets the client narrow the scope of the new access token. A client that narrows on purpose, for example to hand a read-only token to a sub-agent, silently holds a write-capable token.
  - [x] Honour the narrowing for the tokens issued by that refresh (store scopes per token; Verify checks the token's scopes). It is the more restrictive option and matches RFC 6749 §6. _(recommended, built)_
  - [ ] Keep the grant's scopes and ignore a narrower request (current)
  - [ ] Refuse any scope other than the grant's with invalid_scope
  - [ ] Other:
  <!-- review: {"file": "server/internal/oauth/server.go", "lens": "behaviour", "title": "A refresh asking for a narrower scope still gets the grant's wider tokens", "unit": "server-agents"} -->

- [ ] **A88. Where does Approvals sit in the navigation, what shortcut does it get, and what does its badge count?** — built (task agents/11 · web/src/features/shell/nav.ts, Shell.tsx (PendingBadge); docs/SPEC.md R-5.1.2, R-5.1.5)
  The proposal asks for an Approvals queue with a count but not its place or scope; approvals are work across lines.
  - [x] After Lists, `g a`; the badge counts pending proposals in every line the reader works in (not only the switcher's line), and shows "99+" once more than the 100 it reads exist _(recommended, built)_
  - [ ] Last before Settings, no badge
  - [ ] The badge follows the line switcher like the Leads badge
  - [ ] Other:

- [ ] **A89. Which proposals does the Approvals page show first?** — built (task agents/11 · web/src/features/approvals/ApprovalsPage.tsx filtersOf; docs/SPEC.md R-5.1.24)
  A triage queue is about what waits for a decision; decided ones stay reachable through the filter.
  - [x] Pending only by default; the status filter offers Any status, Approved, Rejected and Expired, kept in ?status= _(recommended, built)_
  - [ ] Every status by default
  - [ ] Other:

- [ ] **A90. How does Shift+A approve a selection, and what happens to refusals?** — built (task agents/11 · web/src/features/approvals/api.ts approveEach, ApprovalsPage.tsx; docs/SPEC.md R-5.1.24)
  The server has no bulk command; sequential runs avoid version conflicts between proposals on the same record.
  - [x] One proposal.approve after the other; each refusal is said on its row and that row stays selected; a toast says how many were approved _(recommended, built)_
  - [ ] All at once in parallel
  - [ ] Stop at the first refusal
  - [ ] Other:

- [ ] **A91. Where do the Agent filter's choices come from on the Approvals page?** — built (task agents/11 · web/src/features/approvals/ApprovalsPage.tsx; docs/SPEC.md R-5.1.24)
  Members may review proposals but may not list agents.
  - [x] From the agents of the proposals loaded so far (members get 403 on /v1/agents) _(recommended, built)_
  - [ ] From /v1/agents for owners and admins, and no Agent filter for members
  - [ ] Other:

- [ ] **A92. How do people reach Settings › Agents?** — built (task agents/11 · web/src/features/shell/ShellCommands.tsx, web/src/features/settings/Settings.tsx; docs/SPEC.md R-5.1.5, R-5.1.8)
  The Settings section list lives in web/src/features/settings/Settings.tsx, which agents/11 did not own; the review loop has since added Agents to it (web-agents#1).
  - [x] In the Settings section list, plus a "Go to Agents" palette command for owners and admins (no shortcut letter), the Approvals empty-state link and the Agents link in the pending count _(recommended, built)_
  - [ ] Only the palette command and the links, not in the Settings section list
  - [ ] Give it a `g` shortcut letter of its own
  - [ ] Other:

- [ ] **A93. What are a new API token's default access and expiry?** — built (task agents/11 · web/src/features/agents/Credentials.tsx NewToken; docs/SPEC.md R-5.1.23)
  Commands still follow the agent's policy, so write access is bounded by the server; 90 days matches the middle choice.
  - [x] Read and write, 90 days (choices: read only; 30, 90 or 365 days) _(recommended, built)_
  - [ ] Read only, 30 days
  - [ ] Other:

- [ ] **A94. Which columns does the agents list show?** — built (task agents/11 · web/src/features/agents/AgentsPage.tsx; docs/SPEC.md R-5.1.23)
  No list endpoint carries an agent's last activity; reading history once per row would cost a request per agent.
  - [x] Name with description, status, business lines, waiting proposals (linked to Approvals) and created date; no "last activity" column _(recommended, built)_
  - [ ] Add a last-activity column (one history read per agent)
  - [ ] Other:

- [ ] **A95. Where does a newly created agent open?** — built (task agents/11 · web/src/features/agents/AgentsPage.tsx NewAgent; docs/SPEC.md R-5.1.23)
  An agent can do nothing until it has a token or a connected client.
  - [x] On its Credentials tab, so its first token or client comes next, with a toast saying so _(recommended, built)_
  - [ ] On its Overview tab
  - [ ] Stay on the list
  - [ ] Other:

- [ ] **A96. What do Today's agent panels show, and to whom?** — built (task agents/11 · web/src/features/today/AgentPanels.tsx, Today.tsx; docs/SPEC.md R-5.1.15)
  Members may review proposals (R-3.13.7); no /insights page exists yet.
  - [x] To every role: up to 5 pending proposals and the 5 newest new insights of the switcher's line, the count showing "5+" when there are more; proposals approved in place; insights without a link until an insights page exists _(recommended, built)_
  - [ ] Only to owners and admins
  - [ ] Follow all lines regardless of the switcher
  - [ ] Other:

- [ ] **A97. How does the policy grid save, and is it editable for a deactivated agent?** — built (task agents/11 · web/src/features/agents/PolicyGrid.tsx; docs/SPEC.md R-5.1.23)
  One command per change matches the server; clients hold no business rules about deactivation.
  - [x] Each choice is saved at once as one agent.set_policy with If-Match, and the grid stays editable for a deactivated agent (the server decides) _(recommended, built)_
  - [ ] A Save button for the whole grid
  - [ ] Read-only grid while the agent is deactivated
  - [ ] Other:

- [ ] **A98. How is a proposal's lead record shown?** — built (task agents/11 · web/src/features/approvals/labels.tsx RecordLink; docs/SPEC.md R-5.1.24)
  LeadsPage reads no lead parameter from the address.
  - [x] Named ("Lead: <name>") without a link, since the leads inbox has no address for one lead; deals, people and organisations link to their pages _(recommended, built)_
  - [ ] Link to /leads
  - [ ] Omit the record for leads
  - [ ] Other:

- [ ] **A99. Refusals and selections of proposals that leave the pending list vanish: no row says why, while the bar still counts them as selected** — built (web/src/features/approvals/ApprovalsPage.tsx:154)
  Review (behaviour): R-5.1.24 (assumed, agents.md#a90) says each refusal of a bulk approval is said on its row. But a proposal someone else decided drops out of the pending list that is read again after each approval, so its row is gone. The spec does not say where that refusal should be shown then, or whether such a proposal still counts as selected.
  - [x] Say the refusal in the selection bar as the command in words followed by the reason, until the user clears it. Count only the selected proposals that are still listed, and drop the others from the selection when the list changes. _(recommended, built)_
  - [ ] Keep a snapshot of the refused proposal's row in the list until it is cleared
  - [ ] Current behaviour: the refusal disappears with the row, and the bar keeps counting the proposal as selected
  - [ ] Other:
  <!-- review: {"file": "web/src/features/approvals/ApprovalsPage.tsx", "lens": "behaviour", "title": "Refusals and selections of proposals that leave the pending list vanish: no row says why, while the bar still counts them as selected", "unit": "web-agents"} -->

- [ ] **A100. Where does Insights sit in the sidebar, and what is its keyboard shortcut?** — built (task agents/12 · web/src/features/shell/nav.ts; docs/SPEC.md R-5.1.2, R-5.1.5 (#a100))
  The proposal says there is an Insights feed but not where it goes in the navigation or which letter it uses. i (Lists) and a (Approvals) were already taken.
  - [x] After Approvals, shortcut g n _(recommended, built)_
  - [ ] After Today, shortcut g n
  - [ ] Only as a panel on Today, with no page entry in the sidebar
  - [ ] Other:

- [ ] **A101. How does an admin reach Settings › Outreach?** — built (task agents/12 · web/src/features/shell/ShellCommands.tsx, web/src/features/settings/Settings.tsx; docs/SPEC.md R-5.1.5, R-5.1.8, R-5.1.25 (#a101))
  The settings section list is in web/src/features/settings/Settings.tsx, outside agents/12's paths; the review loop has since added Outreach rules to it, after Agents (web-agents#1).
  - [x] As a section in the settings sidebar after Agents, and from the palette ("Go to Outreach rules", owners and admins) _(recommended, built)_
  - [ ] Only from the palette, not from the settings section list
  - [ ] Other:

- [ ] **A102. How is eligibility shown on contact pages and list rows?** — built (task agents/12 · web/src/features/outreach/Eligibility.tsx; docs/SPEC.md R-5.1.25 (#a102))
  The proposal asks for chips with an explanation tooltip. A tooltip is hard to reach on touch screens and with the keyboard, so the explanation is plain text.
  - [x] A panel per business line with one chip per channel ("Email allowed" / "Email denied by <rule>"), where the country came from, and each rule's explanation as visible text; list rows show the list's channel only _(recommended, built)_
  - [ ] Chips only, with the explanation in a tooltip
  - [ ] Only the best channel, shown in the page header
  - [ ] Other:

- [ ] **A103. Where is the override reason asked, and which length limits apply?** — built (task agents/12 · web/src/features/outreach/Override.tsx, lists/LogTouch.tsx, lists/ListDialogs.tsx, outreach/Drafts.tsx; docs/SPEC.md R-5.1.25 (#a103))
  The server accepts any reason that is not blank and is at most 1,000 characters. A 10-character minimum in the client would refuse reasons the server accepts.
  - [x] Inside the refused dialog itself: the button becomes "Log anyway" / "Add anyway" / "Mark sent anyway"; the reason must not be blank and may be at most 1,000 characters, as the server checks; changing line or channel clears the refusal _(recommended, built)_
  - [ ] A separate override dialog opened from the refusal, requiring 10 to 1,000 characters as the proposal's text says
  - [ ] Other:

- [ ] **A104. Which drafts are shown, and what can be done with them?** — built (task agents/12 · web/src/features/outreach/Drafts.tsx; contacts/ContactPage.tsx; lists/ListPage.tsx; docs/SPEC.md R-5.1.25 (#a104))
  The proposal lists the actions but not which drafts are shown or whether sending asks first.
  - [x] Only drafts still waiting to be sent, with the panel hidden when there are none; Copy, Open in mail app (email drafts to someone with an address), Mark sent (asks first), Discard (asks first) _(recommended, built)_
  - [ ] Every draft including sent and discarded ones, with a status filter
  - [ ] Drafts only on a dedicated page
  - [ ] Other:

- [ ] **A105. What do the Insights feed's defaults and Accept do?** — built (task agents/12 · web/src/features/insights/InsightsPage.tsx; docs/SPEC.md R-5.1.26 (#a105))
  The proposals list has no filter by insight, so filtering by the insight's agent is the closest view.
  - [x] Status defaults to New and the feed follows the switcher's business line; Accept opens Approvals filtered to that agent when it produced proposals (there is no filter by insight) _(recommended, built)_
  - [ ] Show every status by default; stay on the feed after Accept
  - [ ] Accept opens each proposal in turn
  - [ ] Other:

- [ ] **A106. In "Add rule", what does leaving countries, channels or contact bases empty mean?** — built (task agents/12 · web/src/features/outreach/OutreachSettings.tsx AddRuleDialog; docs/SPEC.md R-5.1.25 (#a106))
  The server treats a missing field as "every". The form says this under each field.
  - [x] Every one; for countries this also covers contacts whose country is unknown _(recommended, built)_
  - [ ] Nothing (the rule cannot be saved until something is chosen)
  - [ ] Other:

- [ ] **A107. How are links in an insight's body shown?** — built (task agents/12 · web/src/features/insights/InsightMarkdown.tsx; docs/SPEC.md R-5.1.26 (#a107))
  Insight bodies are written by agents and are untrusted. Showing the host lets a reader spot a misleading link.
  - [x] Only http, https and mailto links are kept; they open in a new tab with rel="noopener noreferrer nofollow" and the site's host shown after the link text; images are not shown _(recommended, built)_
  - [ ] Show the link text only, without the host
  - [ ] Turn links into plain text
  - [ ] Other:

- [ ] **A108. 'Add anyway' overrides the rules for every chosen member, but the dialog shows only one refusal** — built (web/src/features/lists/ListDialogs.tsx:186)
  Review (behaviour): The spec says 'one override covers every target' of add_members (R-3.14.4), and R-5.1.25 says the dialog shows 'the rule, why and the country'. Neither says whether the person must be told what the reason they type will cover. Today the dialog shows one refusal for one unnamed target. The written reason ('Met her at the fair') then lifts the rules for all chosen members, up to 500, and every overridden target is recorded with that one reason. Someone overriding for one contact they know can unknowingly cold-contact hundreds of others. That matters for the outreach rules' purpose and for the audit record.
  - [x] Say in the dialog that the reason covers all <n> chosen members, and name the refused one. This keeps the spec's single-override semantics and makes the scope visible before the person confirms. _(recommended, built)_
  - [ ] Current: 'Add anyway' with one reason covers every chosen member, and the dialog says nothing about how many it covers
  - [ ] Offer the override only when one member is chosen, and otherwise ask to remove the refused member or add them separately
  - [ ] Other:
  <!-- review: {"file": "web/src/features/lists/ListDialogs.tsx", "lens": "behaviour", "title": "'Add anyway' overrides the rules for every chosen member, but the dialog shows only one refusal", "unit": "web-inbound"} -->

- [ ] **A109. How is an agent named on a timeline for members, who may not list agents (R-3.13.3) and get no agent name from the timeline's Actor?** — built (task agents/15 · web/src/features/timeline/api.ts useAgentNames, labels.ts useActorName/useActorBy; docs/SPEC.md R-5.1.11)
  The brief asks for "by <agent>" on every timeline, but Actor.name is empty for agents, and only owners and admins may read the agent list.
  - [x] By name for owners and admins (from GET /v1/agents), "An agent" for members _(recommended, built)_
  - [ ] Add the agent's name to Actor on the server so every reader sees it (outside this task's paths)
  - [ ] "An agent" for everyone, as before
  - [ ] Other:

- [ ] **A110. What form does crm-core's audit-trail view take on a record page?** — built (task agents/15 · web/src/features/timeline/Timeline.tsx AuditTrail; docs/SPEC.md R-5.1.11)
  The spec and proposals say the audit trail reads the history query but give it no UI. Record pages had only the timeline (GET /v1/timeline).
  - [x] A second tab, "Audit trail", in the timeline's History section, reading GET /v1/analysis/history for the record, 50 at a time _(recommended, built)_
  - [ ] Fetch the timeline's events from the history query and merge them with the timeline's notes and activities
  - [ ] A separate tab or page on each record page
  - [ ] Other:

- [ ] **A111. How does an audit-trail entry read, and what does it include?** — built (task agents/15 · web/src/features/timeline/Timeline.tsx AuditEntry; common.json timeline.audit.*)
  Built like the agent's own Activity tab and the brief's wording. The history query returns every event that names the record.
  - [x] The command in words (approvals catalogue), the other records it named, its changes, and "By <actor>" or "By <agent>, approved by <person>"; it includes the note and activity commands the timeline leaves out _(recommended, built)_
  - [ ] The same sentences as the timeline ("Triage moved this deal"), without note and activity commands
  - [ ] Other:

- [ ] **A112. Where does "approved by" go on a timeline event?** — built (task agents/15 · web/src/features/timeline/Timeline.tsx EventEntry)
  Timeline events are already sentences with the actor as subject (R-5.1.11). Putting the approval in a separate line leaves every sentence in all 12 locales unchanged.
  - [x] In the line below the event, before the time: "Approved by <person> · <time>", after the sentence that already names the agent _(recommended, built)_
  - [ ] Inside the sentence: "Triage, approved by Olive, moved this deal"
  - [ ] Other:

- [ ] **A113. Any `v*` tag on any commit, including one never merged to main, publishes the image (and `latest`)** — built (.github/workflows/release.yml:9)
  Review (security): release.yml fires on any pushed tag matching `v*` and publishes once check.yml passes on that commit. Nothing checks that the tagged commit is on main. Anyone who can push a tag can therefore publish `ghcr.io/<owner>/<repository>:latest` from a branch commit that was never reviewed or merged. That includes a contributor whose pushes to main are blocked by branch protection, and a leaked deploy credential. README.md and deploy/README.md tell self-hosters to run these images. The decision (docs/decisions/2026-12-18-releases-...md) says releases run after the gate. It does not say whether a release must come from main, and the repository's tag rulesets cannot be seen from the code.
  - [x] Option 2, the more restrictive one: before logging in to GHCR, add a publish step that fails unless the tagged commit is on origin/main (fetch-depth: 0 is already set). Also recommend a tag ruleset. The check can be loosened later, for example for release branches. _(recommended, built)_
  - [ ] Publish from any `v*` tag whose commit passes the gate (current)
  - [ ] Publish only when the tagged commit is an ancestor of origin/main (a step in publish: `git merge-base --is-ancestor "$GITHUB_SHA" origin/main`), and fail otherwise
  - [ ] Rely on a GitHub tag ruleset restricting who may create `v*` tags, documented in CONTRIBUTING.md/SECURITY.md
  - [ ] Other:
  <!-- review: {"file": ".github/workflows/release.yml", "lens": "security", "title": "Any `v*` tag on any commit, including one never merged to main, publishes the image (and `latest`)", "unit": "dependencies"} -->

## Settled
