# Assumptions: Inbound (leads inbox, CSV import, capture API, product ingest, PQL rules, prospect lists, logged touches)

Proposal: [docs/proposals/inbound.md](../proposals/inbound.md) · its tasks: `discipline tasks list --proposal inbound`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. Who are capture tokens and ingest keys?** — built (docs/proposals/inbound.md §Q1)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] integration principals built here (a token or key that may run only `capture.submit` or `ingest.record`, in one business line), with agents' API tokens added on the same mechanism later _(recommended, built)_
  - [ ] wait for the `agents` proposal and make a form backend an agent with a policy
  - [ ] Other:

- [ ] **A2. Who manages capture tokens?** — built (docs/proposals/inbound.md §Q2)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] owners and admins (permission `settings`, like ingest keys) _(recommended, built)_
  - [ ] members too, for the lines they can access
  - [ ] Other:

- [ ] **A3. Do capture tokens expire?** — built (docs/proposals/inbound.md §Q3)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] only if an expiry is set when creating one; revocable at any time, with "last used" shown _(recommended, built)_
  - [ ] after one year by default
  - [ ] always within 90 days
  - [ ] Other:

- [ ] **A4. May a capture create deals directly?** — built (docs/proposals/inbound.md §Q4)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] yes, when the token was created with "allow deals"; leads only otherwise _(recommended, built)_
  - [ ] always (any pipeline of the token's line)
  - [ ] leads only in v0.1
  - [ ] Other:

- [ ] **A5. Contact basis of a captured or ingested contact without recorded consent?** — built (docs/proposals/inbound.md §Q5)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] `inbound` for a new relationship; an existing basis is never weakened and `do_not_contact` never changed _(recommended, built)_
  - [ ] `cold` until a person sets it
  - [ ] Other:

- [ ] **A6. How is the ingest signing secret kept?** — built (docs/proposals/inbound.md §Q6)
  HMAC needs the secret itself to verify, so it cannot be stored as a one-way hash like tokens. Options:
  - [x] derived from a new server setting `CRM_INGEST_KEY` and a stored salt, so the database holds nothing that signs or verifies; rotating the setting invalidates all ingest keys _(recommended, built)_
  - [ ] derived from the existing `CRM_SESSION_KEY` (no new setting, but rotating it to sign everyone out also breaks every product's ingest)
  - [ ] stored encrypted under a server key
  - [ ] Other:

- [ ] **A7. Which lead does a product event go to?** — built (docs/proposals/inbound.md §Q7)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] one lead per person and product: later events attach to it whatever its status (a disqualified lead shows the new activity; a person can reopen it); a new lead only when there is none _(recommended, built)_
  - [ ] a new lead when the existing one is disqualified or converted and a `signup` or `trial_started` arrives
  - [ ] Other:

- [ ] **A8. Organisation of a product user?** — built (docs/proposals/inbound.md §Q8)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] only from the event's organisation fields (name, domain) _(recommended, built)_
  - [ ] also from the email's domain, except free-mail providers on a list kept as data
  - [ ] Other:

- [ ] **A9. Do `subscribed` and `cancelled` change the relationship?** — built (docs/proposals/inbound.md §Q9)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] yes: `subscribed` → `customer`, `cancelled` → `former` for the product's line (other statuses untouched, never `do_not_contact`) _(recommended, built)_
  - [ ] no: signals only, a person changes the status
  - [ ] Other:

- [ ] **A10. What does a PQL rule match do?** — built (docs/proposals/inbound.md §Q10)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] flags the lead as PQL with the rule's score and sorts it first; the status stays for a person or agent to triage _(recommended, built)_
  - [ ] also moves the lead to `qualified`
  - [ ] Other:

- [ ] **A11. Contact basis of imported contacts?** — built (docs/proposals/inbound.md §Q11)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] chosen for the whole file in the dry-run step, preselected `cold`, with an explanation of what it means for outreach; a mapped column may override it per row _(recommended, built)_
  - [ ] no default: the import cannot run until one is chosen
  - [ ] `cold` always, changed afterwards
  - [ ] Other:

- [ ] **A12. When an imported row matches an existing record?** — built (docs/proposals/inbound.md §Q12)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] fill only empty fields, by default; "skip" and "overwrite" can be chosen per import _(recommended, built)_
  - [ ] skip by default
  - [ ] overwrite by default
  - [ ] Other:

- [ ] **A13. Disqualification reasons?** — built (docs/proposals/inbound.md §Q13)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] a fixed list (`not_a_fit`, `no_budget`, `no_response`, `competitor`, `duplicate`, `spam`, `other`) plus an optional note, so reports can count them _(recommended, built)_
  - [ ] free text only
  - [ ] a list each workspace edits
  - [ ] Other:

- [ ] **A14. Does logging a touch move a ProspectList member?** — built (docs/proposals/inbound.md §Q14)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] yes: a touch for a member who is `to_contact` sets `contacted`; other statuses change only by hand _(recommended, built)_
  - [ ] no: statuses change only by hand
  - [ ] Other:

- [ ] **A15. What is the outreach hook's method called?** — built (task inbound/01 · server/internal/command/outreach.go (OutreachScoped); docs/SPEC.md §3.14)
  The two accepted proposals name it differently. It's a technical name users never see, and easy to rename. Recorded in the decision 2026-12-15-outreach-hook-outreachtargets-on-the-input-enforced-when-the.md.
  - [x] OutreachTargets() []OutreachTarget (what the agents proposal names it; its outreach-rule check is what reads it) _(recommended, built)_
  - [ ] Outreach() []OutreachTarget (what the inbound proposal §3 names it)
  - [ ] Other:

- [ ] **A16. How is it enforced that every outreach command implements the hook?** — built (task inbound/01 · server/internal/command/outreach.go (checkOutreach), command.go (NewRegistry))
  The command package can't see the app's commands, and checking when the registry is built covers every registry, tests' and the server's. touch.log and prospect_list.add_members don't exist yet, so nothing changes until step 11.
  - [x] NewRegistry refuses a command listed in command.OutreachCommands whose input lacks OutreachScoped (ErrOutreachUnscoped), so the server can't start without it _(recommended, built)_
  - [ ] Only a registry test in the app package (inbound proposal §3)
  - [ ] Other:

- [ ] **A17. How does an outreach override travel, and what are its limits?** — built (task inbound/01 · server/internal/command/outreach.go (OutreachOverride, OutreachOverridden), layer.go (prepare); docs/SPEC.md §3.14)
  The two proposals conflict. I built the inbound version, which this step's brief specifies; agents/01 and agents/05 will have to reconcile the two.
  - [x] An optional input field outreachOverride {reason}: not blank, at most 1,000 characters, checked by the layer, recorded in the event's arguments (inbound proposal §3) _(recommended, built)_
  - [ ] Options.OutreachOverride from a CRM-Outreach-Override header, 10–1,000 characters, in a new events.outreach_override column (agents proposal §3)
  - [ ] Other:

- [ ] **A18. What happens when an outreach input's targets are incomplete (no line, not exactly one of person and organisation, a nil id, an unknown channel)?** — built (task inbound/01 · server/internal/command/outreach.go (checkOutreachTargets), layer.go)
  An input's own validation should refuse whatever would leave a target incomplete. The check stops a broken hook from reaching the rule check later.
  - [x] The layer treats it as a server bug (an error that is not a *command.Error, so a 500), checked after the input's own validation _(recommended, built)_
  - [ ] No check until the outreach-rule check exists
  - [ ] Other:

- [ ] **A19. Where does the IntegrationScope check sit in the default chain?** — built (task inbound/01 · server/internal/command/checks.go (DefaultChecks))
  Only the order of refusals changes: a permission refusal comes before a scope refusal. Both are 403 forbidden.
  - [x] After RolePermission, before BusinessLineAccess _(recommended, built)_
  - [ ] First in the chain
  - [ ] Other:

- [ ] **A20. The actor kind 'integration' is added and the database accepts it everywhere, but the API's actor enums still list only user, agent and system** — built (server/internal/command/actor.go:27)
  Review (contracts): Nothing in the spec, decisions or proposals says how the web should name an integration actor (a capture token or ingest key) in the timeline and attribution sentences. Before this change it fell through to 'A former member' in sentences and the 'System' badge.
  - [x] A generic 'An integration' in sentences and an 'Integration' badge, in all 12 locales (Dutch: 'Een koppeling' / 'Koppeling') _(recommended, built)_
  - [ ] The token's or key's own name, which the server would look up and return in Actor.name
  - [ ] Treat it as the CRM itself ('The CRM' / 'System')
  - [ ] Other:
  <!-- review: {"file": "server/internal/command/actor.go", "lens": "contracts", "title": "The actor kind 'integration' is added and the database accepts it everywhere, but the API's actor enums still list only user, agent and system", "unit": "server-core"} -->

- [ ] **A21. inbound/02 needs Go entry points in crm-core packages it does not own (deal/, contact/, activity/, search/). How should that be resolved?** — built (task inbound/02 · not blocking: a technical choice of paths, settled by the agent on 2026-12-15, docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md · server/internal/deal/deals.go:105 (createDeal unexported); server/internal/contact/people.go:155 and organisations.go:157 (createPerson/createOrganisation, which hold the dedupe, unexported); server/internal/contact/relationships.go:111 (createRelationship unexported); server/internal/activity/timeline.go:22-28 and :132 (closed EntityType set and exists switch, no registration); server/internal/search/search.go:155 (fixed people/organisations/deals kinds, no registration))
  Proposal §1 and §3 say leads use crm-core's deal creation, match-or-create, relationship upsert, and timeline and search 'registration points' as Go functions called inside the command's transaction. None of these exist as exported functions. The only way to build the step inside its owned paths is to copy crm-core's deal and person logic (rank placement, stage history, dedupe) into internal/lead/. That breaks 'through crm-core's deal creation' and the duplication gate.
  - [ ] (a, recommended) Widen inbound/02's owns to server/internal/deal/, server/internal/contact/, server/internal/activity/ and server/internal/search/. The changes there are small: thin exported in-transaction wrappers (deal.Create, contact.MatchOrCreatePerson/Organisation, contact.EnsureRelationship) and a lead entity type plus hit kind in the timeline and in search, each with tests. _(recommended, built)_
  - [ ] (b) Add a task before inbound/02 that adds those exported entry points and registration points to crm-core's packages, and make inbound/02 depend on it.
  - [ ] (c) Build inbound/02 without them: lead.create takes existing person and organisation ids only, lead.convert waits for a later task, and leads are left out of the timeline and search. This drifts from the proposal's §3 table and §6 step.
  - [ ] Other:

- [ ] **A22. Is CRM_INGEST_KEY required at start, as the proposal says, or optional, with product ingest off when it is unset?** — built (task inbound/06 · server/internal/config/config.go (parseIngestKey); docs/SPEC.md §4.6 table and R-3.10.2; deploy/.env.example; marked docs/assumptions/inbound.md#a22)
  Making it required breaks every test environment and the smoke/e2e stacks, all outside this task's paths. Self-hosters who don't use ingest also need no extra secret.
  - [x] Optional: unset turns ingest off (ingest_key.create answers 409 ingest_not_configured, the endpoint 503 ingest_unavailable); it must not be the session key _(recommended, built)_
  - [ ] Required at start, as proposal §3 says (needs changes in testutil, scripts/stack.sh, CI and crmd's tests, outside this task)
  - [ ] Other:

- [ ] **A23. Which event fields are required, and how strict is validation?** — built (task inbound/06 · server/internal/ingest/event.go (ProductEvent.Validate, DecodeEvent); docs/SPEC.md R-3.10.4; marked #a23)
  SPEC §3.10 says each event carries an external user id and an email, but sets no limits on the fields.
  - [x] id 1–200; type built-in or ^[a-z][a-z0-9_.]{0,63}$; occurredAt RFC 3339; user.externalId and user.email (one bare address) required; organisation optional but with a name or domain, country alpha-2; properties a JSON object of at most 16 KiB kept as sent; unknown fields refused; no control characters _(recommended, built)_
  - [ ] Email optional (externalId alone identifies the user); unknown fields ignored for forward compatibility
  - [ ] Other:

- [ ] **A24. Do requests count toward a key's 600-a-minute limit before or after the signature is verified?** — built (task inbound/06 · server/internal/ingest/endpoint.go (authenticate); docs/SPEC.md R-3.10.3; marked #a24)
  The proposal says 'limited per key (600 requests a minute)' and doesn't say which requests count.
  - [x] After: only requests whose signature matches count, so someone without the secret cannot use up a key's limit _(recommended, built)_
  - [ ] Before: every request naming the key id counts, which also caps unsigned floods per key id
  - [ ] Other:

- [ ] **A25. Does a key of an archived product still sign requests?** — built (task inbound/06 · server/internal/ingest/endpoint.go; docs/SPEC.md R-3.10.3; marked #a25)
  Archived products 'stay for the records that name them' (R-3.2); the spec says nothing about ingest for them.
  - [x] Yes: the endpoint doesn't check the product's archive state (no new key can be created for an archived product); step 07's ingest.record may refuse the event _(recommended, built)_
  - [ ] No: the endpoint refuses requests from keys of archived products with 401
  - [ ] Other:

- [ ] **A26. How is ingest wired into the server without changing crmd's main.go?** — built (task inbound/06 · server/internal/app/commands.go; docs/decisions/2026-12-15-the-ingest-endpoint-is-an-adapter-in-package-ingest-ingest-r.md)
  The task doesn't own server/cmd/crmd/. This is a technical choice, recorded as a decision.
  - [x] An optional app.WithIngest(store, secrets) option on app.Commands and App.MountAPI; ingest stays off in crmd until a task that owns server/cmd/crmd passes it _(recommended, built)_
  - [ ] Required parameters on Commands/MountAPI (breaks main.go, outside the task)
  - [ ] Other:

- [ ] **A27. How do the outreach targets of prospect_list.add_members (each member on the list's channel) get the line and channel, when the outreach hook can't read the database?** — built (task inbound/11 · server/internal/prospect/members.go (AddMembersInput); docs/SPEC.md R-3.11.2 (#a27))
  The hook's OutreachTargets() is a pure method on the input, and the proposal says targets are on the list's channel.
  - [x] The input carries businessLineId and channel as the caller read them; another line is 422 prospect_list_other_line, another channel 409 prospect_list_channel_mismatch _(recommended, built)_
  - [ ] The later outreach check reads the list in the transaction
  - [ ] channel is optional and defaults to the list's
  - [ ] Other:

- [ ] **A28. How are the activity types linkedin and sms registered, which the brief says this step registers?** — built (task inbound/11 · server/internal/prospect/touch.go (touchType); docs/SPEC.md R-3.11.4 (#a28))
  server/internal/activity/ is outside the task's paths; activity_type.create itself needs the settings permission.
  - [x] Added on first use by touch.log as the workspace's own types, labelled LinkedIn / SMS ('<label> (<key>)' if another type in use has that label); an existing type with the key is used as it is, even archived; this happens under the data permission _(recommended, built)_
  - [ ] Make them built-in types (changes package activity and the web, outside this task)
  - [ ] Add them for every workspace by migration plus a trigger
  - [ ] Other:

- [ ] **A29. Is a touch's summary required, and what is the activity's subject?** — built (task inbound/11 · server/internal/prospect/touch.go (LogTouchInput, SubjectOf); docs/SPEC.md R-3.11.4 (#a29))
  Activities need a subject of 1–200 characters, and server-written text would need translating into 12 locales.
  - [x] summary required (1–2,000 characters, not blank); the subject is its first non-blank line, cut to 200 characters; the description is the summary _(recommended, built)_
  - [ ] An optional separate subject field
  - [ ] summary optional, with a server-written subject
  - [ ] Other:

- [ ] **A30. When is the touch's activity due and done, who is it assigned to, and where is its business line?** — built (task inbound/11 · server/internal/prospect/touch.go; server/migrations/00014_prospect_lists.sql; docs/SPEC.md R-3.11.4 (#a30))
  An activity carries a business line only when it is linked to a deal (database CHECK).
  - [x] Due and done at occurredAt (default now, at most 5 minutes in the future); assigned to the person who logs it; linked only to the person or organisation; no line on the activity row, but the event names it in the touch's line; direction stored in activities.direction _(recommended, built)_
  - [ ] Done at the logging time (now), due at occurredAt
  - [ ] A separate touches table that holds the line and channel
  - [ ] Other:

- [ ] **A31. May a touch logged with a listId use a channel other than the list's?** — built (task inbound/11 · server/internal/prospect/touch.go (touchMember); docs/SPEC.md R-3.11.4 (#a31))
  The proposal links the touch to the list's member but says nothing about the channel.
  - [x] Yes: the member still moves from to_contact to contacted _(recommended, built)_
  - [ ] No: refuse a channel other than the list's
  - [ ] Other:

- [ ] **A32. Is a list's name unique among archived lists too?** — built (task inbound/11 · server/migrations/00014_prospect_lists.sql (prospect_lists_name); docs/SPEC.md R-3.11.1 (#a32))
  The proposal says 'unique per line case-insensitively'.
  - [x] Yes, unique per line whatever its case, archived lists included, so unarchiving never clashes _(recommended, built)_
  - [ ] Only among lists in use, with a check when unarchiving
  - [ ] Other:

- [ ] **A33. How do the member commands name members, and do they check versions?** — built (task inbound/11 · server/internal/prospect/members.go; docs/SPEC.md R-3.11.3 (#a33))
  Bulk commands of up to 500; the proposal names neither the ids nor the version check.
  - [x] By member ids (1–500); no If-Match; removal deletes the member row and the event keeps who it was; set_member_status allows any status from any status; excluded needs a reason (422 excluded_reason_required) and other statuses refuse one (422 excluded_reason_unwanted) _(recommended, built)_
  - [ ] By person and organisation ids
  - [ ] Each member's version through If-Match
  - [ ] Other:

- [ ] **A34. What shape do the two queries have?** — built (task inbound/11 · server/internal/app/commands.go; server/internal/prospect/queries.go; docs/SPEC.md R-3.11.5 (#a34))
  The existing queries use businessLine; a line has few lists.
  - [x] GET /v1/prospect-lists takes businessLine and archived, is not paged, and gives counts per status plus total; members come in the order they were added, with name and deleted, paged by cursor _(recommended, built)_
  - [ ] A 'line' parameter as the proposal writes it; members newest first
  - [ ] Other:

- [ ] **A35. What does an archived list still allow?** — built (task inbound/11 · server/internal/prospect/lists.go (lockList); docs/SPEC.md R-3.11.1 (#a35))
  The proposal only names archive and unarchive.
  - [x] Nothing: it keeps its members, but updates, member changes and touches are 409 prospect_list_archived until it is unarchived _(recommended, built)_
  - [ ] Member status changes and touches still run on an archived list
  - [ ] Other:

- [ ] **A36. What does touch.log do when types in use already have both labels a registered type may take (LinkedIn and 'LinkedIn (linkedin)', SMS and 'SMS (sms)')?** — built (task inbound/11 · server/internal/prospect/touch.go (touchType); docs/SPEC.md R-3.11.4)
  R-3.11.4 gives the label '<label> (<key>)' when another type has the label, but not what happens when that label is taken too (review question server-inbound#5).
  - [x] Refuse the touch with 409 activity_type_label_taken and write nothing; an admin renames or archives one of the clashing types _(recommended, built)_
  - [ ] Register the type under a further label (e.g. '<label> (<key>) 2')
  - [ ] Log the touch without registering a type
  - [ ] Other:

- [ ] **A37. Unwritten: touch.log fails with 409 activity_type_label_taken when both candidate labels are in use** — built (server/internal/prospect/touch.go:254)
  Review (behaviour): R-3.11.4 (assumed, #a28) says the first linkedin/sms touch registers the type labelled LinkedIn/SMS, or "<label> (<key>)" when another type in use has the label. It does not say what happens when both labels are taken. The code then refuses the whole touch with 409 activity_type_label_taken. Example: a workspace with types "SMS" (key text) and "SMS (sms)" (key texting) cannot log any SMS touch until someone renames or archives a type. The user sees an error about activity types while logging an outbound message.
  - [x] Keep the current refusal, but document it in R-3.11.4 with its error code so clients can show what to fix. The case is rare and an admin can resolve it by renaming a type. _(recommended, built)_
  - [ ] Refuse the touch with 409 activity_type_label_taken (current), and state this in the spec
  - [ ] Fall back to a further unique label (e.g. "SMS 2") so the touch always succeeds
  - [ ] Register the type with its key as the label ("sms") as a last resort
  - [ ] Other:
  <!-- review: {"file": "server/internal/prospect/touch.go", "lens": "behaviour", "title": "Unwritten: touch.log fails with 409 activity_type_label_taken when both candidate labels are in use", "unit": "server-inbound"} -->

- [ ] **A38. When lead.create creates a new person and also names an organisation, is the person linked to that organisation?** — built (task inbound/02 · server/internal/lead/commands.go (createLead, subjectPerson); docs/SPEC.md R-3.5.1 (#a38))
  The proposal says lead.create matches or creates both but is silent on linking them. Linking mirrors what a form submission implies.
  - [x] Yes: a newly created person is linked to the lead's organisation _(recommended, built)_
  - [ ] No: the person and the organisation stay unlinked
  - [ ] Other:

- [ ] **A39. Does lead.create give the person or organisation a relationship with the line?** — built (task inbound/02 · server/internal/lead/commands.go, convert.go; docs/SPEC.md R-3.5.1 (#a39))
  Creating relationships for every unqualified lead (spam included) would fill the relationship lists.
  - [x] No: only lead.convert creates relationships (status prospect) _(recommended, built)_
  - [ ] Yes: create a prospect relationship when the lead is created
  - [ ] Other:

- [ ] **A40. What does lead.set_score do when no score is given?** — built (task inbound/02 · server/internal/lead/commands.go (SetScoreInput); docs/SPEC.md R-3.5.2 (#a40))
  An agent needs some way to withdraw a score it set.
  - [x] Clears the score and who set it _(recommended, built)_
  - [ ] Refuses with 422
  - [ ] Other:

- [ ] **A41. Are status moves strict, so a no-op move such as qualifying an already qualified lead is refused?** — built (task inbound/02 · server/internal/lead/transition.go; docs/SPEC.md R-3.5.3 (#a41))
  Strict moves surface an agent's stale view. Disqualify is allowed from new and from qualified; reopen from disqualified only, as docs/proposals/inbound.md §Leads has it; converted is final.
  - [x] Strict: any move the table does not list is 409 lead_status_conflict _(recommended, built)_
  - [ ] Idempotent: a move to the current status succeeds and changes nothing
  - [ ] Other:

- [ ] **A42. What does lead.convert copy to the deal?** — built (task inbound/02 · server/internal/lead/convert.go; docs/SPEC.md R-3.5.4 (#a42))
  The proposal says conversion creates the deal through crm-core but does not say which fields carry over.
  - [x] The lead's title (unless one is given), organisation, owner and tags, with the person as a participant in role other _(recommended, built)_
  - [ ] Only the organisation and the person
  - [ ] Other:

- [ ] **A43. Can notes and activities be attached to leads?** — built (task inbound/02 · server/internal/activity/timeline.go, store/queries/activities.sql; docs/SPEC.md R-3.5.6, R-3.7.9 (#a43))
  Attaching them needs migrations to activities and notes and changes to their commands, beyond this step. Ingest (step 07) records signals, not activities.
  - [x] Not yet: a lead's timeline shows only the events naming it _(recommended, built)_
  - [ ] Add lead_id to notes and activities now
  - [ ] Other:

- [ ] **A44. Does merging people or organisations move their leads to the survivor?** — built (task inbound/02 · docs/SPEC.md R-3.5.6 (#a44); server/internal/contact merge (unchanged))
  The merged record's leads stay linked to it. The one-lead-per-person-and-product rule would also need resolving on merge.
  - [x] Not yet: a follow-up task (merge is crm-core's command) _(recommended, built)_
  - [ ] Move them in this step
  - [ ] Other:

- [ ] **A45. What does a lead search hit carry?** — built (task inbound/02 · server/internal/search/search.go (LeadHit); docs/SPEC.md R-3.3.9 (#a45))
  This matches the shape of a deal hit (crm-core#a96).
  - [x] The id, title, business line and status _(recommended, built)_
  - [ ] The above plus the person's name and the score
  - [ ] Other:

- [ ] **A46. What is the line filter of GET /v1/leads called?** — built (task inbound/02 · server/internal/app/commands.go (LeadsInput))
  This keeps it consistent with the other list queries.
  - [x] businessLine (as the prospect queries use, inbound A34) _(recommended, built)_
  - [ ] line
  - [ ] Other:

- [ ] **A47. What does pql=false mean in GET /v1/leads?** — built (task inbound/02 · server/internal/lead/queries.go, store/queries/leads.sql)
  With a boolean filter, false naturally means the complement.
  - [x] Only the leads that are not PQLs _(recommended, built)_
  - [ ] No filter
  - [ ] Other:

- [ ] **A48. What source does lead.create record?** — built (task inbound/02 · server/internal/lead/lead.go (sourceOf))
  Letting the caller choose would let anyone claim the source ingest.
  - [x] agent for an agent, api for an integration, manual otherwise (import and ingest set their own) _(recommended, built)_
  - [ ] Let the caller choose the source
  - [ ] Other:

- [ ] **A49. What do the inbox counts include?** — built (task inbound/02 · server/internal/lead/queries.go (InboxCounts), GET /v1/leads/counts)
  These feed the inbox's badges.
  - [x] Per line, the leads in use by status plus newPql (new leads that are PQLs) _(recommended, built)_
  - [ ] Only the count of new leads
  - [ ] Other:

- [ ] **A50. Can a lead of any status be updated?** — built (task inbound/02 · server/internal/lead/commands.go (updateLead))
  Correcting a converted or disqualified lead's data is harmless.
  - [x] Yes: title, target, owner, tags and custom fields on any lead that is not deleted _(recommended, built)_
  - [ ] Only new and qualified leads
  - [ ] Other:

- [ ] **A51. With deleted=true, ListLeads returns deleted and in-use leads, but R-3.5.6 says it should return only the deleted ones** — built (server/internal/store/queries/leads.sql:65)
  Review (contracts): docs/SPEC.md R-3.5.6 says the lead list's `deleted` filter gives "the deleted ones instead". ListLeads filters on `(@include_deleted::boolean OR l.deleted_at IS NULL)`, so with deleted=true it returns every lead, deleted and in use. The generated contract disagrees with itself: the parameter says "true: deleted ones too" and the operation says "deleted ones only with deleted=true". People and deals (R-3.3.x line 313, R-3.6 line 528) use the 'too' meaning. A UI or agent written from the spec (a 'Deleted leads' view, say) would get the whole inbox. The spec and the code contradict each other, so which one is right is a product call.
  - [x] Keep 'deleted ones too', the same as the people and deal lists. Change R-3.5.6 to say so and record it as an assumption in docs/assumptions/inbound.md. _(recommended, built)_
  - [ ] Deleted ones too (current query and parameter text, the same as people and deals): correct R-3.5.6's wording
  - [ ] Deleted ones instead (spec wording): change the query to `(l.deleted_at IS NOT NULL) = @include_deleted` and the parameter description
  - [ ] Other:
  <!-- review: {"file": "server/internal/store/queries/leads.sql", "lens": "contracts", "title": "With deleted=true, ListLeads returns deleted and in-use leads, but R-3.5.6 says it should return only the deleted ones", "unit": "server-store"} -->

- [ ] **A52. lead.reopen: the spec's table allows qualified → new, but the proposal and the code allow only disqualified → new** — built (server/internal/lead/transition.go:31)
  Review (behaviour): docs/SPEC.md R-3.5.3 (added in this change) lists `lead.reopen` from `qualified`, `disqualified` to `new`. docs/proposals/inbound.md §Leads says `disqualified` → `new`, and so do the transition table, the command's description ("A disqualified lead becomes new again") and TestTransitionTable. So reopening a qualified lead gets 409 lead_status_conflict, although the spec says it is allowed. People and agents who read the spec or the MCP tool description get different answers, and whether a qualified lead can be sent back to new changes how triage works in the UI.
  - [x] Reopen only from disqualified, as the proposal and the code have it. Correct the R-3.5.3 table and record the choice in docs/assumptions/inbound.md (#a41 covers strict moves). _(recommended, built)_
  - [ ] Reopen only from disqualified (current code, the proposal); correct the spec table
  - [ ] Reopen from qualified and disqualified (the spec table); change the transition table, the description and the tests
  - [ ] Other:
  <!-- review: {"file": "server/internal/lead/transition.go", "lens": "behaviour", "title": "lead.reopen: the spec's table allows qualified \u2192 new, but the proposal and the code allow only disqualified \u2192 new", "unit": "server-inbound"} -->

- [ ] **A53. `deleted=true` on /v1/leads adds the deleted leads, while SPEC R-3.5.6 says it lists the deleted ones instead** — built (server/internal/app/commands.go:265)
  Review (contracts): SPEC R-3.5.6 describes `deleted` as '(the deleted ones instead)'. The code (LeadsInput.Deleted to Filter.Deleted to IncludeDeleted in ListLeads), the field doc ('true: deleted ones too') and the leads.list description ('deleted ones only with deleted=true') all return deleted and live leads together. The other lists (people, organisations, deals; SPEC lines 313 and 528) also add the deleted records. The spec and the published contract disagree, and a client built from the spec would expect a 'trash' view that shows only deleted leads.
  - [x] Keep the current behaviour, which matches the other lists, and change R-3.5.6 to say 'and `deleted` (`true`: the deleted ones too)'. _(recommended, built)_
  - [ ] Keep the current behaviour (deleted ones too, as every other list does) and correct the spec text of R-3.5.6
  - [ ] Change /v1/leads so deleted=true returns only the deleted leads, as R-3.5.6 says, which then differs from the other lists
  - [ ] Other:
  <!-- review: {"file": "server/internal/app/commands.go", "lens": "contracts", "title": "`deleted=true` on /v1/leads adds the deleted leads, while SPEC R-3.5.6 says it lists the deleted ones instead", "unit": "server-core"} -->

- [ ] **A54. Which statuses lead.reopen accepts: the contract and code say only disqualified, the spec and A41 say qualified too** — built (api/openapi.yaml)
  Review (contracts): The /v1/commands/lead.reopen description says 'A disqualified lead becomes new again ... any other status is 409 lead_status_conflict', and server/internal/lead/transition.go:31 (pinned by transition_test.go:21) allows only disqualified -> new. docs/SPEC.md R-3.5.3 says `lead.reopen` goes from `qualified`, `disqualified` to `new`, and docs/assumptions/inbound.md#a41 says 'reopen from qualified and from disqualified'. The accepted proposal (docs/proposals/inbound.md:225) lists only `disqualified` -> `new`. An agent that reads the spec and reopens a qualified lead it qualified by mistake gets 409 lead_status_conflict. A UI built from the spec would offer a button that always fails. The documents disagree with each other, so this is a question, not a defect.
  - [x] Disqualified only, as the accepted proposal says and the code and contract already do: correct the spec table in R-3.5.3 and the wording of A41. This is the more restrictive option and can be widened later. _(recommended, built)_
  - [ ] Disqualified only (current contract and code, as in the proposal): correct R-3.5.3's table and the A41 text
  - [ ] Qualified and disqualified (as the spec and A41 say): add StatusQualified to ActionReopen's from list and update the command description and transition test
  - [ ] Other:
  <!-- review: {"file": "api/openapi.yaml", "lens": "contracts", "title": "Which statuses lead.reopen accepts: the contract and code say only disqualified, the spec and A41 say qualified too", "unit": "web"} -->

- [ ] **A55. lead.reopen: the contract and code reopen only disqualified leads, while SPEC R-3.5.3 and assumption A41 also allow reopening qualified ones** — built (api/openapi.yaml:10740)
  Review (contracts): SPEC R-3.5.3 has `lead.reopen | qualified, disqualified | new`, and docs/assumptions/inbound.md A41 says "reopen from qualified and from disqualified". The accepted proposal (docs/proposals/inbound.md:225) says only `disqualified → new`. The code (server/internal/lead/transition.go: ActionReopen from []Status{StatusDisqualified}), its test (transition_test.go:21) and the contract (summary "Reopen a disqualified lead", description "A disqualified lead becomes new again") follow the proposal. An agent or client that reads the spec and calls lead.reopen on a qualified lead gets 409 lead_status_conflict, which the spec says should not happen. As things stand, a qualified lead can only be disqualified or converted and can never go back to the inbox's new state. The documents contradict each other, so someone has to decide which is right.
  - [x] Reopen from qualified and disqualified, as the spec and A41 say (the spec is the more recent written intent, and it gives a qualified lead a way back). Add StatusQualified to ActionReopen's from list, update transition_test.go, change the lead.reopen summary and description in commands.go to "A qualified or disqualified lead becomes new again", and run `make gen`. _(recommended, built)_
  - [ ] Reopen only from disqualified, as the proposal, code and contract have it now; correct SPEC R-3.5.3 and the A41 text
  - [ ] Reopen from qualified and disqualified, as SPEC R-3.5.3 and A41 have it; change transition.go, its test, the command's summary and description, and regenerate the contract
  - [ ] Other:
  <!-- review: {"file": "api/openapi.yaml", "lens": "contracts", "title": "lead.reopen: the contract and code reopen only disqualified leads, while SPEC R-3.5.3 and assumption A41 also allow reopening qualified ones", "unit": "api-contract"} -->

- [ ] **A56. Which key converts the current lead in keyboard triage?** — built (task inbound/03 · web/src/features/leads/LeadsPage.tsx (TRIAGE table); docs/SPEC.md R-5.1.18 #a56)
  The proposal names single-key actions but not which key converts. Since the shortest sequence wins, c on its own would block quick add's c-prefixed shortcuts.
  - [x] v (c already starts quick add's two-key shortcuts c d/p/o/a) _(recommended, built)_
  - [ ] c, with quick add moved to other keys
  - [ ] Other:

- [ ] **A57. Where can a lead be added quickly?** — built (task inbound/03 · web/src/features/leads/LeadsPage.tsx, NewLead.tsx; R-5.1.18 #a57)
  R-5.1.16 lists the Create group's quick adds; leads are not among them.
  - [x] On the leads page only (header button, n, the palette) _(recommended, built)_
  - [ ] Also in the shell's Create group as c l
  - [ ] Other:

- [ ] **A58. Does the lead drawer show history, notes and activities?** — built (task inbound/03 · web/src/features/leads/LeadDrawer.tsx; R-5.1.18 #a58)
  The shared timeline component supports only deals, people and organisations; notes and activities are not linked to leads (A43); signals come in step 10.
  - [x] Not yet: details, score, attribution and consent only _(recommended, built)_
  - [ ] Show the timeline of lead events
  - [ ] Other:

- [ ] **A59. What links does the empty inbox show?** — built (task inbound/03 · web/src/features/leads/LeadsPage.tsx (IMPORT_PATH, INTEGRATIONS_PATH); R-5.1.18 #a59)
  The import and integrations pages are built by later tasks.
  - [x] Add lead always; Import a CSV and (owners and admins) Connect a form or product only once /import and /settings/integrations exist _(recommended, built)_
  - [ ] Always show all three
  - [ ] Other:

- [ ] **A60. What does the Leads badge in the navigation count?** — built (task inbound/03 · web/src/features/shell/Shell.tsx (NewLeadsBadge), nav.ts; R-5.1.2, R-5.1.18 #a60)
  The spec asks for a badge but doesn't say what it counts or where Leads sits in the navigation.
  - [x] New leads in the line the switcher shows (every line under All lines); hidden at 0 or when the counts can't be read; Leads after Today, g l _(recommended, built)_
  - [ ] New PQL leads only
  - [ ] Qualified leads waiting for conversion
  - [ ] Other:

- [ ] **A61. How do actions started from the drawer behave, and do qualify and reopen ask for confirmation?** — built (task inbound/03 · web/src/features/leads/LeadsPage.tsx (actions); R-5.1.18 #a61)
  The spec doesn't say.
  - [x] The drawer closes first; qualify and reopen act at once and confirm in a toast _(recommended, built)_
  - [ ] The drawer stays open behind dialogs; ask before qualifying
  - [ ] Other:

- [ ] **A62. What does the new-lead form ask for?** — built (task inbound/03 · web/src/features/leads/NewLead.tsx; R-5.1.18 #a62)
  R-3.5.1 says what lead.create takes; the form's defaults are not specified.
  - [x] Line (the switcher's, else the first), a person by name with an optional email, or an existing organisation, an optional title, the owner (the reader by default) _(recommended, built)_
  - [ ] Require an email for a person
  - [ ] Other:

- [ ] **A63. What happens after a conversion?** — built (task inbound/03 · web/src/features/leads/ConvertDialog.tsx; R-5.1.18 #a63)
  The proposal doesn't say.
  - [x] Not shown optimistically; a 'is now a deal' dialog offers Open deal or Back to leads _(recommended, built)_
  - [ ] Go straight to the new deal
  - [ ] Other:

- [ ] **A64. Is deleting and restoring leads offered in the inbox?** — built (task inbound/03 · web/src/features/leads/LeadsPage.tsx; R-5.1.18 #a64)
  The task lists triage actions only.
  - [x] Not yet (the commands exist, no UI) _(recommended, built)_
  - [ ] A Delete action in the row menu and drawer, with Undo
  - [ ] Other:

- [ ] **A65. How does Enter open the current lead?** — built (task inbound/03 · web/src/features/leads/LeadsPage.tsx; R-5.1.18 #a65)
  A page-wide Enter would also fire on a focused filter or Show more.
  - [x] j/k move the focus to the lead's title button, so Enter is that button's own _(recommended, built)_
  - [ ] A page-wide Enter shortcut
  - [ ] Other:

- [ ] **A66. What are the inbox's address parameters?** — built (task inbound/03 · web/src/features/leads/LeadsPage.tsx (filtersFrom); R-5.1.18 #a66)
  Other lists keep their filters in the address (R-5.1.6); these parameter names follow that pattern.
  - [x] ?line, ?status (default new), ?pql=1|0, ?owner, ?source, ?q _(recommended, built)_
  - [ ] Keep the filters in local state, not the address
  - [ ] Other:

- [ ] **A67. Which words do the translations use for leads and deals?** — built (task inbound/03 · web/src/i18n/locales/*/leads.json)
  Terminology choice for each market; it can be changed later.
  - [x] fr Prospects/affaire, es trato/embudo, it trattativa, fi liidit/kauppa, de Leads/Deal, and so on per the existing catalogues _(recommended, built)_
  - [ ] Different market terms
  - [ ] Other:

- [ ] **A68. What does a second capture into a person's open lead change on that lead?** — built (task inbound/04 · server/internal/capture/submit.go (repeatChanges, openLead); docs/SPEC.md R-3.9.3)
  The proposal says the repeat capture 'adds attribution to the timeline and returns that lead' but not whether the lead's own fields (attribution, consent, tags, custom fields) change.
  - [x] Nothing on the lead; the capture's event names it and lists the attribution and consent it brought as changes from null, so the lead's timeline shows them _(recommended, built)_
  - [ ] Overwrite the lead's attribution with the latest touch
  - [ ] Keep a list of all touches on the lead
  - [ ] Other:

- [ ] **A69. Does a capture of an organisation without a person find the organisation's open lead?** — built (task inbound/04 · server/internal/capture/submit.go (openLeadOf); docs/SPEC.md R-3.9.3)
  The dedupe rule in the proposal names only a person who has an open lead.
  - [x] Yes: the organisation's newest open lead without a person is answered (created false) _(recommended, built)_
  - [ ] No: every organisation-only capture opens a new lead
  - [ ] Other:

- [ ] **A70. Does a capture with `deal` look for an existing open deal?** — built (task inbound/04 · server/internal/capture/submit.go (openDeal))
  The proposal's dedupe rule covers leads only; Idempotency-Key still prevents duplicates from retries.
  - [x] No: it always opens a new deal _(recommended, built)_
  - [ ] Answer an open deal of the person in the same pipeline instead
  - [ ] Other:

- [ ] **A71. What contact basis does the organisation's relationship get when the person gave consent?** — built (task inbound/04 · server/internal/capture/basis.go, submit.go (relate); docs/SPEC.md R-3.9.4)
  Q5/a5 says consent gives `consent`, but not whose relationship that applies to when both a person and an organisation are captured.
  - [x] inbound (consent is a person's), under the same never-weaken rule _(recommended, built)_
  - [ ] consent, like the person's
  - [ ] Other:

- [ ] **A72. What basis does an agent's capture give?** — built (task inbound/04 · server/internal/capture/basis.go (MergeBasis); docs/SPEC.md R-3.9.4)
  capture.submit is open to agents, but crm-core refuses agents any basis other than cold (contact.ErrAgentWarmsContact).
  - [x] cold for new relationships, and no existing basis is raised (agents never set another basis) _(recommended, built)_
  - [ ] inbound or consent like any capture
  - [ ] Refuse agent captures that would warm a contact
  - [ ] Other:

- [ ] **A73. Which values does capture's `source` accept?** — built (task inbound/04 · server/internal/capture/submit.go (SubmitCaptureInput.Source); docs/SPEC.md R-3.9.3)
  The proposal says 'source (default api)' while the lead's source is a closed enum that includes ingest, which is reserved for product ingest.
  - [x] api (default), manual, agent, import; never ingest _(recommended, built)_
  - [ ] api only
  - [ ] Free text, separate from the lead's source enum
  - [ ] Other:

- [ ] **A74. What is a captured person's name when the form gives none?** — built (task inbound/04 · server/internal/capture/submit.go (SubmitPerson.name))
  person.create requires a name, while the capture input makes email the only required person field.
  - [x] name, else 'firstName lastName', else the email address _(recommended, built)_
  - [ ] Refuse a person without a name
  - [ ] Other:

- [ ] **A75. Does a lead capture create relationships with the line?** — built (task inbound/04 · server/internal/capture/submit.go (relate))
  lead.create creates no relationship (assumption a39), but Q5's contact basis is a relationship's field.
  - [x] Yes, for the person and the organisation, status prospect, so the contact basis rule has something to apply to _(recommended, built)_
  - [ ] No, as lead.create (a39): only on conversion
  - [ ] Other:

- [ ] **A76. What does capture.submit answer?** — built (task inbound/04 · server/internal/capture/submit.go (Captured))
  A token that matches an existing person by email could otherwise read that person's CRM data.
  - [x] Ids only (created, leadId or dealId, personId, organisationId, changes), so a token learns nothing about the records it matched _(recommended, built)_
  - [ ] The full lead with its person and organisation
  - [ ] Other:

- [ ] **A77. Does ownerEmail also own the new relationships?** — built (task inbound/04 · server/internal/capture/submit.go (relate))
  The proposal names an owner for the capture without saying which records it applies to.
  - [x] Yes: the lead or deal and the new relationships _(recommended, built)_
  - [ ] Only the lead or deal
  - [ ] Other:

- [ ] **A78. May an agent's capture record consent on the lead?** — built (server/internal/capture/submit.go:524)
  Review (ai): R-3.9.4 says an agent's capture gives new relationships cold and changes no existing one, because agents never set another basis. consentOf still stores the agent's consent (wording, givenAt, sourceUrl) on the lead (TestSubmitByAnAgent passes Consent and only checks the basis). The lead page and API then show 'the consent it was captured with' as GDPR Art. 7(1) evidence, although an untrusted agent wrote it, possibly from text found in an email. The spec does not say whether an agent may record consent at all.
  - [x] Refuse a capture with consent from an agent (403 forbidden, detail 'agents cannot record consent'). This is the more restrictive option, it matches agents never setting another basis, and it can be loosened later. Add a test and mark the spec as assumed. _(recommended, built)_
  - [ ] Store it as now: the agent's consent is kept on the lead, and the basis stays cold
  - [ ] Refuse a capture with consent from an agent (403 forbidden with a detail: agents cannot record consent)
  - [ ] Accept the capture but drop the consent from an agent, and say so in the answer
  - [ ] Other:
  <!-- review: {"file": "server/internal/capture/submit.go", "lens": "ai", "title": "May an agent's capture record consent on the lead?", "unit": "server-inbound"} -->

- [ ] **A79. Is a consent givenAt in the future, or far in the past, accepted?** — built (server/internal/capture/submit.go:591)
  Review (behaviour): consentOf takes any givenAt the caller sends. A form backend with a wrong clock, or a token holder, can record consent given in 2030, or backdated years, and the lead keeps it as evidence of when consent was given (GDPR Art. 7(1)). The spec says only 'givenAt, else now'. There is a precedent for logged times: touch.log's occurredAt is at most 5 minutes in the future (docs/assumptions/inbound.md, A30).
  - [x] Refuse a givenAt more than 5 minutes in the future with 422 invalid_input and accept any past time, as touch.log does for occurredAt. Test it and mark the spec as assumed. _(recommended, built)_
  - [ ] Accept any time (current behaviour)
  - [ ] Refuse a givenAt more than 5 minutes in the future (422 invalid_input), any past time accepted
  - [ ] Refuse a future givenAt and one older than a set age
  - [ ] Other:
  <!-- review: {"file": "server/internal/capture/submit.go", "lens": "behaviour", "title": "Is a consent givenAt in the future, or far in the past, accepted?", "unit": "server-inbound"} -->

- [ ] **A80. Where is the consent of a capture that opens a deal kept?** — built (server/internal/capture/submit.go:333)
  Review (behaviour): R-3.9.3 says consent is 'kept on the lead with when and where it was given, so consent can be shown'. With deal instead of lead, no lead exists. The person's relationship is raised to consent, but the wording, givenAt and sourceUrl survive only in the event's raw arguments, with givenAt unresolved when absent. The deal, person and relationship views show no consent record. The basis now says 'consent' with no visible evidence behind it.
  - [x] Return the event's changes with the resolved consent (wording, givenAt resolved to now, sourceUrl) on the deal path too, as the repeat-lead path does, so the timeline shows it. List it as an assumption, and propose a consent record on the relationship as a follow-up. _(recommended, built)_
  - [ ] Keep it as now: in the event arguments only
  - [ ] Record it on the relationship or the person (a consent record) for both paths
  - [ ] Refuse consent together with deal (422 invalid_input) until a home exists
  - [ ] Other:
  <!-- review: {"file": "server/internal/capture/submit.go", "lens": "behaviour", "title": "Where is the consent of a capture that opens a deal kept?", "unit": "server-inbound"} -->

- [ ] **A81. crm_capture_total counts an idempotent replay as another 'created' (or 'existing') capture, although nothing ran** — built (server/internal/app/capture.go:59)
  Review (behaviour): R-3.9.3 tells form backends to send the submission id as the Idempotency-Key, so retries are expected. A replay returns Result{Replayed: true, Output: capture.Captured{Created: true}}, and captureResult labels it 'created', defined in its comment as 'a lead or a deal was opened', although the replay opened nothing. Each retry of one form submission inflates the created count. R-3.9.6 lists only created/existing/refused/failed and says nothing about replays, so the right label is not settled.
  - [x] Count replays under a new label, result="replayed" (res.Replayed), and add it to R-3.9.6, so dashboards of opened leads stay true and retries stay visible. Add a test case with Replayed: true. _(recommended, built)_
  - [ ] Count replays under their original label (current behaviour)
  - [ ] Skip replays: do not count them at all
  - [ ] Other:
  <!-- review: {"file": "server/internal/app/capture.go", "lens": "behaviour", "title": "crm_capture_total counts an idempotent replay as another 'created' (or 'existing') capture, although nothing ran", "unit": "server-core"} -->

- [ ] **A82. How is a new capture token shown once?** — built (task inbound/05 · web/src/features/integrations/CaptureTokens.tsx (ShownOnce); docs/SPEC.md R-5.1.19 (#a82))
  The proposal says "shown once in a copy field with a ready curl example and the warning" but not where it appears.
  - [x] In a dialog after creating it: a warning that it is shown only now, the token in a read-only field with "Copy token", the curl example with "Copy example"; closing it removes the token from the page _(recommended, built)_
  - [ ] Shown in a banner on the page above the table until the person dismisses it
  - [ ] Shown in the create dialog itself, which turns into the result
  - [ ] Other:

- [ ] **A83. How is a token's expiry chosen and shown?** — built (task inbound/05 · web/src/features/integrations/api.ts (expiryOf, lastDayOf, dayProblem), CaptureTokens.tsx (NewToken); docs/SPEC.md R-5.1.19 (#a83))
  R-3.9.1 takes an optional expiresAt in the future; the UI form is not specified. Date fields elsewhere are typed as YYYY-MM-DD (records' DateInput).
  - [x] An optional last day typed as YYYY-MM-DD, today or later on the reader's clock; sent as the start of the next day there; the table shows that last day or "Never" _(recommended, built)_
  - [ ] A fixed choice of 30 days, 90 days, 1 year or never
  - [ ] A date and time picker sending the exact moment
  - [ ] Other:

- [ ] **A84. What does the ready curl example contain?** — built (task inbound/05 · web/src/features/integrations/api.ts (curlExample); docs/SPEC.md R-5.1.19 (#a84))
  The proposal asks for "a ready curl example" without saying what it holds.
  - [x] POST to the workspace's own address /v1/commands/capture.submit with Authorization: Bearer <token>, Content-Type, an example Idempotency-Key, and a body with the token's line, a person (ada@example.com, Ada Lovelace) and attribution (utmSource, pageUrl); plus advice to run it from a server and send each form submission's id as the key _(recommended, built)_
  - [ ] Just the minimal body (line and email)
  - [ ] Examples in several languages (shell, Node)
  - [ ] Other:

- [ ] **A85. Does part 1 offer renaming tokens or narrowing the list to a line?** — built (task inbound/05 · web/src/features/integrations/CaptureTokens.tsx; docs/SPEC.md R-5.1.19 (#a85))
  The step lists create, revoke and last used; R-3.9.1 also has rename and a line filter.
  - [x] No: list, create and revoke only; capture_token.rename and the businessLine filter exist in the API but aren't offered yet _(recommended, built)_
  - [ ] Offer rename in the row menu and a line filter now
  - [ ] Other:

- [ ] **A86. What are capture tokens called in each language?** — built (task inbound/05 · web/src/i18n/locales/*/integrations.json; docs/SPEC.md R-5.1.19 (#a86))
  The product's name for these has no settled translation in the existing catalogues; a native reviewer may prefer other words, especially for nl and fi.
  - [x] Erfassungstoken (de), jeton de capture (fr), token de captura (es), token di acquisizione (it), insamlingstoken (sv), keruutunnus (fi), innsamlingstoken (nb), capturetoken (nl), indsamlingstoken (da) _(recommended, built)_
  - [ ] Keep the English "capture token" in every language
  - [ ] Other:

- [ ] **A87. Should a stray click outside or Esc close the shown-once token dialog?** — built (web/src/features/integrations/CaptureTokens.tsx:281)
  Review (behaviour): ShownOnce uses the design system's Dialog. Per ui/overlay/Dialog.tsx, Esc, the close button and a click on the scrim all close it. Closing discards the secret for good: setCreated(null), and the token can't be shown again. A single accidental click outside the panel, for example while switching to the terminal to paste, means revoking the token and creating another. R-5.1.19 and assumption inbound.md#a82 say the token is shown once in a dialog and gone when closed, but not which gestures close it.
  - [x] Only 'Done' and the close button close it. Ignore a click outside, and keep Esc for keyboard users. Record this as an assumption under inbound.md#a82. _(recommended, built)_
  - [ ] Current: Esc, the close button and a click outside close it like any dialog
  - [ ] Only 'Done' and the close button close it; ignore a click outside (onPointerDownOutside preventDefault) and keep Esc
  - [ ] Ask 'Close without copying?' when nothing was copied yet
  - [ ] Other:
  <!-- review: {"file": "web/src/features/integrations/CaptureTokens.tsx", "lens": "behaviour", "title": "Should a stray click outside or Esc close the shown-once token dialog?", "unit": "web-inbound"} -->

- [ ] **A88. Does a later product event change the person's name or email addresses?** — built (task inbound/07 · server/internal/ingest/record.go (findPerson); docs/SPEC.md R-3.10.6 #a88)
  The proposal says the product user id finds the person 'even after the email changes', but not whether the person's record is updated.
  - [x] No: an event changes no person's name or addresses; the product user id keeps finding them _(recommended, built)_
  - [ ] Add the event's new email address to the person
  - [ ] Update the person's name from user.name
  - [ ] Other:

- [ ] **A89. How is an event's organisation matched when it gives a name but no domain?** — built (task inbound/07 · server/internal/ingest/record.go (findOrganisation); store query FindPersonOrganisationByName; docs/SPEC.md R-3.10.6 #a89)
  Organisations are deduplicated by domain only (R-3.3.3). Without a domain, every event of that user would otherwise create another organisation.
  - [x] Among the person's own organisations by name (any case), else a new organisation _(recommended, built)_
  - [ ] Always create a new organisation
  - [ ] Ignore organisations without a domain
  - [ ] Other:

- [ ] **A90. Which relationship statuses do subscribed and cancelled change, and for whom?** — built (task inbound/07 · server/internal/ingest/record.go (RelationshipAfter); docs/SPEC.md R-3.10.6 #a90)
  The answer to Q9 says subscribed makes a customer and cancelled a former one, 'other statuses untouched'. It does not say whether a partner becomes a customer, or whether the organisation's relationship moves too.
  - [x] Any status except do_not_contact, for both the person's and the organisation's relationship with the product's line _(recommended, built)_
  - [ ] Only prospect and active, and only the person's relationship
  - [ ] Only the person's relationship
  - [ ] Other:

- [ ] **A91. Does an event open a new lead when the person's lead for the product was deleted?** — built (task inbound/07 · server/internal/ingest/record.go (attachLead); docs/SPEC.md R-3.10.6 #a91)
  Q7 says 'a new lead only when there is none'. The unique index on person and product only counts leads in use.
  - [x] Yes: a deleted lead is not in use, so a new lead opens (restoring the old one is then 409 lead_exists) _(recommended, built)_
  - [ ] No: attach the event to the deleted lead
  - [ ] Other:

- [ ] **A92. What is the title of a lead that ingest opens?** — built (task inbound/07 · server/internal/ingest/record.go (LeadTitle); docs/SPEC.md R-3.10.6 #a92)
  The proposal says 'title from the person and the product' without a format.
  - [x] '<person's name> · <product's name>', with the person's name cut to fit 200 characters _(recommended, built)_
  - [ ] The person's name only
  - [ ] '<product's name>: <person's name>'
  - [ ] Other:

- [ ] **A93. Do required custom lead fields hold up a product event?** — built (task inbound/07 · server/internal/ingest/record.go (attachLead / CreateIngestLead); docs/SPEC.md R-3.10.6 #a93)
  Refusing would drop product events silently once an admin adds a required lead field. Required person fields still refuse an event, because that rule lives in crm-core's person.create.
  - [x] No: an ingested lead is created with empty custom values, since an event cannot supply them _(recommended, built)_
  - [ ] Yes: refuse the event as invalid_input, as capture and lead.create do
  - [ ] Other:

- [ ] **A94. How are a lead's signals read?** — built (task inbound/07 · server/internal/app/commands.go (signals.list), server/internal/ingest/signals.go; docs/SPEC.md R-3.10.7 #a94)
  Package lead is outside this task's paths, and inbound/10 (the lead drawer UI) needs to read signals.
  - [x] A separate query, GET /v1/leads/{id}/signals: the 50 newest by occurredAt, deleted lead or not, with the lead's line access _(recommended, built)_
  - [ ] Embedded in GET /v1/leads/{id} as the proposal sketched
  - [ ] Other:

- [ ] **A95. signals.person_id cannot follow a person merge (no UPDATE grant), but R-3.3.8 says every reference to the merged record moves, and the PQL index keys on person_id** — built (server/migrations/00018_product_users_signals.sql:54)
  Review (contracts): R-3.3.8 says a merge moves every reference to the merged person to the survivor. Task inbound/13 will make merges move leads too. The migration makes signals fully append-only (GRANT SELECT, INSERT), so no merge can move signals.person_id. After a merge, the merged person's signals keep pointing at the deleted person. signals_pql (workspace_id, person_id, product_id, type, occurred_at) exists for 'PQL evaluation reads a person's signals of a product', so a PQL rule evaluated for the survivor would miss every signal recorded before the merge. product_users can move (UPDATE (person_id) is granted); signals cannot. Neither the spec nor the decision says which way is intended, and fixing it later means changing the migration or the PQL design.
  - [x] Grant UPDATE (person_id) on signals only, move it in person.merge alongside the other references, and extend the isolation test's column list. Signals stay append-only in everything the product sent. _(recommended, built)_
  - [ ] Current: signals are fully append-only; person_id stays on the merged person, and PQL and other readers must follow merged_into or go by lead
  - [ ] Grant UPDATE (person_id) on signals (as product_users has); person.merge moves the merged person's signals to the survivor, and the event content stays immutable
  - [ ] Drop person_id from signals and derive the person from the lead (which merges will move), re-keying the PQL index on lead_id
  - [ ] Other:
  <!-- review: {"file": "server/migrations/00018_product_users_signals.sql", "lens": "contracts", "title": "signals.person_id cannot follow a person merge (no UPDATE grant), but R-3.3.8 says every reference to the merged record moves, and the PQL index keys on person_id", "unit": "server-store"} -->

- [ ] **A96. Which signals does a lead's PQL evaluation read?** — built (task inbound/08 · server/internal/pql/commands.go (signalsOf), server/internal/store/queries/pql.sql (ListPqlSignals); docs/SPEC.md R-3.10.9 #a96)
  The proposal says 'over the person's signals' and the signals index is keyed by person and product. After a deleted lead is replaced, the new lead inherits the earlier signals.
  - [x] Every signal of the lead's person for the lead's product, whichever of the person's leads it was recorded on (built, #a96) _(recommended, built)_
  - [ ] Only the signals recorded on this lead
  - [ ] Other:

- [ ] **A97. How does a property_at_least condition read a signal's property?** — built (task inbound/08 · server/internal/pql/evaluate.go, number.go; docs/SPEC.md R-3.10.8 #a97)
  The proposal calls this condition monotone in signals, which rules out 'latest value only'. API decimals are strings, never floats.
  - [x] Any signal of that type, ever, whose top-level property is a JSON number at least the value; the value is an exact decimal sent as a string; strings like "5" and nested properties never match (built, #a97) _(recommended, built)_
  - [ ] Only the latest signal of the type
  - [ ] Also nested paths, and numeric strings
  - [ ] Other:

- [ ] **A98. How is the count_at_least window measured?** — built (task inbound/08 · server/internal/pql/evaluate.go (holds); docs/SPEC.md R-3.10.8 #a98)
  There is no nightly job, so windows are checked only when an event arrives. Leaving out events dated slightly ahead (clock skew) could leave a lead unflagged until the next event.
  - [x] withinDays 24-hour periods back from the time of evaluation; a signal exactly at the start counts, and so does one dated slightly ahead of the server's clock (built, #a98) _(recommended, built)_
  - [ ] Calendar days in the workspace's time zone
  - [ ] Leave out signals dated after the server's time
  - [ ] Other:

- [ ] **A99. Does a PQL change bump the lead's version and updatedAt?** — built (task inbound/08 · server/internal/store/queries/pql.sql (SetLeadsPql); docs/SPEC.md R-3.10.9 #a99)
  If it bumped the version, every matching event would make a person's open lead drawer answer 409 on their next action.
  - [x] No: an If-Match the person read earlier stays valid (built, #a99) _(recommended, built)_
  - [ ] Yes, like every other change to the lead
  - [ ] Other:

- [ ] **A100. How are rules deleted, and what else holds for them?** — built (task inbound/08 · server/internal/pql/commands.go; docs/SPEC.md R-3.10.8 #a100)
  The proposal lists only create, update and delete. Leads keep the ids of deleted rules their last evaluation matched.
  - [x] pql_rule.delete is permanent (no restore); updating a deleted rule is 409 pql_rule_deleted; names need not be unique; an archived product takes no new rule, but its existing rules can still change (built, #a100) _(recommended, built)_
  - [ ] Soft delete with a restore command
  - [ ] Rule names unique per product
  - [ ] Other:

- [ ] **A101. What does a rule change's event name?** — built (task inbound/08 · server/internal/pql/commands.go (evaluated); docs/SPEC.md R-3.10.9 #a101)
  A product has at most a few thousand leads, so the event stays bounded.
  - [x] The rule, the product and every lead whose rules or score changed, so the change shows on those leads' timelines (built, #a101) _(recommended, built)_
  - [ ] Only the rule and the product
  - [ ] Other:

- [ ] **A102. Does ingest.record evaluate its lead whatever the lead's status?** — built (task inbound/08 · server/internal/ingest/record.go, server/internal/pql/commands.go (EvaluateLead); docs/SPEC.md R-3.10.9 #a102)
  The proposal says 'ingest.record re-evaluates its lead' without limiting it, and A7 attaches events to a lead whatever its status.
  - [x] Yes, whatever the status: a disqualified or converted lead shows when its product use now matches (built, #a102) _(recommended, built)_
  - [ ] Only new and qualified leads, as rule changes do
  - [ ] Other:

- [ ] **A103. Who may read the PQL rules and the match preview?** — built (task inbound/08 · server/internal/app/pql.go, server/internal/pql/queries.go; docs/SPEC.md R-3.10.10 #a103)
  The inbox's PQL badge shows rule names to members, but only owners and admins edit rules.
  - [x] Anyone who may work in the product's line reads the rules (the inbox shows matched rule names); the preview is for owners and admins only (built, #a103) _(recommended, built)_
  - [ ] Both for owners and admins only
  - [ ] Other:

- [ ] **A104. Does a leads import open a second lead for someone who already has an open lead in the line?** — built (task inbound/09 · server/internal/csvimport/plan.go (lead plan); docs/SPEC.md R-3.9.9 #a104)
  The proposal says rows that only match existing people still get a lead, but says nothing about people who already have an open lead.
  - [x] No: a person (or, without one, an organisation) with an open lead in the line gets none; that row is update or unchanged, as capture does (#a68) _(recommended, built)_
  - [ ] Yes: every row opens a new lead
  - [ ] Other:

- [ ] **A105. Does an import change the status or contact basis of an existing relationship?** — built (task inbound/09 · server/internal/csvimport/plan.go (relationships); docs/SPEC.md R-3.9.9 #a105)
  Q12 settles fields of people and organisations, not relationships; changing a basis by import could warm a contact.
  - [x] No: an existing relationship only gets the import's and the row's tags added, even with overwrite _(recommended, built)_
  - [ ] Overwrite also replaces status and basis with the row's or the import's
  - [ ] Other:

- [ ] **A106. With overwrite, do empty cells clear fields, and are phones replaced?** — built (task inbound/09 · server/internal/csvimport/plan.go; docs/SPEC.md R-3.9.9 #a106)
  Spreadsheet exports often leave cells empty that were never meant as deletions.
  - [x] No: an empty cell never clears a field, and a phone number is added after the person's existing ones, never replacing them _(recommended, built)_
  - [ ] Empty cells clear fields and the phone replaces the existing ones
  - [ ] Other:

- [ ] **A107. How are organisations without a domain matched?** — built (task inbound/09 · server/internal/csvimport/plan.go; docs/SPEC.md R-3.9.9 #a107)
  crm-core matches organisations by domain only; matching by name could merge different companies.
  - [x] Rows of one file share them by name; they are never matched to existing workspace organisations by name (only by domain) _(recommended, built)_
  - [ ] Also match existing organisations by name
  - [ ] Other:

- [ ] **A108. Which record do a row's relationship status and basis columns apply to?** — built (task inbound/09 · server/internal/csvimport/plan.go; docs/SPEC.md R-3.9.9 #a108)
  A people row also creates the organisation's relationship; a person's consent is not the organisation's.
  - [x] The row's own subject (its person, or its organisation in an organisations import); other records of the row get the import's choices _(recommended, built)_
  - [ ] Every record of the row
  - [ ] Other:

- [ ] **A109. Do people and organisations imports without a business line create relationships?** — built (task inbound/09 · server/internal/csvimport/mapping.go; docs/SPEC.md R-3.9.9 #a109)
  The proposal requires a line only for leads imports.
  - [x] No: without a line there are no relationships, and relationship columns are refused _(recommended, built)_
  - [ ] Require a line for every import
  - [ ] Other:

- [ ] **A110. What may an agent import?** — built (task inbound/09 · server/internal/csvimport/commands.go (checkAgent); docs/SPEC.md R-3.9.10 #a110)
  Section 2 says agents never set a basis other than cold.
  - [x] Cold basis only and no basis column (403 forbidden otherwise), since agents never warm a contact _(recommended, built)_
  - [ ] Agents may choose any basis
  - [ ] Other:

- [ ] **A111. Who may read imports and previews?** — built (task inbound/09 · server/internal/csvimport/queries.go; docs/SPEC.md R-3.9.11 #a111)
  While an upload keeps its file, the sample holds personal data.
  - [x] Anyone with permission data who may work in the import's line; an import without a line is readable by every such member _(recommended, built)_
  - [ ] Only whoever uploaded it, plus owners and admins
  - [ ] Other:

- [ ] **A112. Which custom field types can be imported?** — built (task inbound/09 · server/internal/csvimport/mapping.go (importable); docs/SPEC.md R-3.9.9 #a112)
  Money needs a currency, and references need ids a CSV rarely has.
  - [x] All except money and person or organisation references _(recommended, built)_
  - [ ] All, with money parsed from amount plus currency and references by id
  - [ ] Other:

- [ ] **A113. Which cell formats are accepted?** — built (task inbound/09 · server/internal/csvimport/cells.go, country.go; docs/SPEC.md R-3.9.9 #a113)
  Exports from other CRMs use labels and localised country names.
  - [x] Booleans true/false/yes/no/1/0; select options by key or label; lists split at , ; |; countries as codes or names in 10 languages _(recommended, built)_
  - [ ] Keys and codes only
  - [ ] Other:

- [ ] **A114. How are rows numbered, and how many errors are kept?** — built (task inbound/09 · server/internal/csvimport/sniff.go, commands.go (resultOf); docs/SPEC.md R-3.9.7, R-3.9.10 #a114)
  A person fixing the file looks for the line in their editor.
  - [x] The file line a record starts on; the first 1000 row errors are kept and the rest counted _(recommended, built)_
  - [ ] Data row index; all errors kept
  - [ ] Other:

- [ ] **A115. How is a quote out of place handled?** — built (task inbound/09 · server/internal/csvimport/sniff.go; docs/SPEC.md R-3.9.7 #a115)
  Lenient reading shifts cells silently.
  - [x] The whole file is refused (import_file_invalid) with the line it fails on _(recommended, built)_
  - [ ] Read leniently (LazyQuotes)
  - [ ] Other:

- [ ] **A116. What does import.discard do to an import that already ran, was discarded or expired?** — built (task inbound/09 · server/internal/csvimport/commands.go (discard); docs/SPEC.md R-3.9.10 #a116)
  Discarding is idempotent cleanup from the wizard.
  - [x] Nothing: it answers the import unchanged _(recommended, built)_
  - [ ] 409 like import.run
  - [ ] Other:

- [ ] **A117. How long does an upload keep its file?** — built (task inbound/09 · server/internal/csvimport/record.go (Lifetime), commands.go (upload); docs/SPEC.md R-3.9.8 #a117)
  The proposal keeps the upload so a reload resumes, but sets no lifetime.
  - [x] 7 days; once past it reads as expired and is refused, and its file is deleted on the workspace's next upload _(recommended, built)_
  - [ ] A shorter lifetime with a cleanup job
  - [ ] Other:

- [ ] **A118. Do the import's tags also go on the leads it creates?** — built (task inbound/09 · server/internal/csvimport/plan.go (lead plan); docs/SPEC.md R-3.9.9 #a118)
  The proposal gives tags for every row without saying which record carries them.
  - [x] Yes: the lead gets the same tags as the relationship _(recommended, built)_
  - [ ] Relationship only
  - [ ] Other:

- [ ] **A119. An import adds a phone number past the 20 a person may have, after which person.update refuses the person's phones** — built (server/internal/csvimport/plan.go:590)
  Review (behaviour): With duplicates=overwrite (or fill_empty for a person with no phone), what a row does when its phone number is new to a matched person who already has contact.MaxPhones (20) numbers. The spec says a number is only ever added (a106) and that a person has at most 20, but not what happens when the two meet.
  - [x] Leave the number out of the plan silently: the person stays at 20 and the row's other changes still apply _(recommended, built)_
  - [ ] Report it as a row error with a new code (e.g. too_many_phones), so the row is an error
  - [ ] Keep the number and drop the person's oldest one
  - [ ] Other:
  <!-- review: {"file": "server/internal/csvimport/plan.go", "lens": "behaviour", "title": "An import adds a phone number past the 20 a person may have, after which person.update refuses the person's phones", "unit": "server-inbound"} -->

- [ ] **A120. How does Settings › Integrations choose which product's ingest keys and PQL rules to show?** — built (task inbound/10 · web/src/features/integrations/Integrations.tsx; docs/SPEC.md R-5.1.19 (#a120))
  The proposal shows keys and rules per product but doesn't say how a product is chosen.
  - [x] A product picker kept in ?product=, defaulting to the first product in use; with no product, 'No products yet' links to Settings › Products _(recommended, built)_
  - [ ] One section per product, all expanded
  - [ ] Other:

- [ ] **A121. What do the shown-once ingest key's signing examples contain?** — built (task inbound/10 · web/src/features/integrations/ingest.ts, IngestKeys.tsx; R-5.1.19 (#a121))
  The capture token dialog shows a ready curl call with the token in it; this mirrors that.
  - [x] A shell example (openssl + curl) and a Node example (node:crypto + fetch), with the secret written in and one sample signup event _(recommended, built)_
  - [ ] Examples that read the key ID and secret from environment variables
  - [ ] Only a description of the signing scheme
  - [ ] Other:

- [ ] **A122. Is a file over 5 MB refused before upload?** — built (task inbound/10 · web/src/features/import/UploadStep.tsx; R-5.1.20 (#a122))
  The server limit is 5 MB; checking in the page saves uploading a file that will be refused.
  - [x] Yes: the page says so and sends nothing _(recommended, built)_
  - [ ] Send it and show the server's 413
  - [ ] Other:

- [ ] **A123. Are tags for every row and a list of earlier imports offered?** — built (task inbound/10 · web/src/features/import/; R-5.1.20 (#a123))
  The server accepts tags for every row and lists imports; this step builds only the wizard's core flow.
  - [x] Not yet _(recommended, built)_
  - [ ] Offer them now
  - [ ] Other:

- [ ] **A124. How many refused rows does the dry run list?** — built (task inbound/10 · web/src/features/import/MappingStep.tsx; R-5.1.20 (#a124))
  The preview endpoint answers the first 200 rows' plans plus the total counts.
  - [x] Those among the first 200 rows the preview answers, with a note saying so _(recommended, built)_
  - [ ] Fetch and list all of them
  - [ ] Other:

- [ ] **A125. Where is the import reached from?** — built (task inbound/10 · web/src/features/leads/LeadsPage.tsx; R-5.1.18 (#a125))
  R-5.1.18 asked for the link once the page exists; other entry points are outside this task's paths.
  - [x] The Leads header and the empty inbox (kind=leads, the line filled in); not from the People header (features/contacts isn't this task's) and not from the navigation _(recommended, built)_
  - [ ] Also add it to the People and Organisations headers and the navigation
  - [ ] Other:

- [ ] **A126. Can two columns be mapped to the same target?** — built (task inbound/10 · web/src/features/import/MappingStep.tsx; R-5.1.20 (#a126))
  The server refuses a mapping that uses a target twice.
  - [x] No: a target another column has is listed but can't be chosen _(recommended, built)_
  - [ ] Allow it and let the server refuse
  - [ ] Other:

- [ ] **A127. What does a new PQL rule start with?** — built (task inbound/10 · web/src/features/integrations/RuleDialog.tsx, pql.ts; R-5.1.19 (#a127))
  A rule needs at least one condition; starting with a complete one shows the preview straight away.
  - [x] One 'Signed up' condition, with its preview asked for at once _(recommended, built)_
  - [ ] An empty condition with no preview until it is filled in
  - [ ] Other:

- [ ] **A128. Which values does the rule dialog check before sending?** — built (task inbound/10 · web/src/features/integrations/RuleDialog.tsx, pql.ts; R-5.1.19 (#a128))
  The same limits the server enforces, so the person sees which field is wrong.
  - [x] The score (a whole number 1–100) and the condition numbers (counts and days whole numbers, a property's value a decimal), said at the fields once saving was tried _(recommended, built)_
  - [ ] Send everything and show the server's 422
  - [ ] Other:

- [ ] **A129. Which leads show product activity in the drawer?** — built (task inbound/10 · web/src/features/leads/LeadDrawer.tsx; R-5.1.18 (#a129))
  Signals exist only for product leads.
  - [x] Only leads with a product: their signals newest first, properties as 'key: value · …' text; other leads show none _(recommended, built)_
  - [ ] Show the section, empty, on every lead
  - [ ] Other:

- [ ] **A130. Can ingest keys be renamed?** — built (task inbound/10 · web/src/features/integrations/IngestKeys.tsx; R-5.1.19 (#a130))
  The server has no rename command for ingest keys.
  - [x] No (as with capture tokens) _(recommended, built)_
  - [ ] Add renaming
  - [ ] Other:

- [ ] **A131. How is the contact-basis choice explained in the dry run?** — built (task inbound/10 · web/src/i18n/locales/*/import.json options.basisText; R-5.1.20)
  The import defaults to Cold, the basis the outreach rules allow least; warmer bases widen outreach for every row.
  - [x] 'The basis records on what grounds you may contact the people in this file. Choose anything warmer than Cold only if it holds for every row.' _(recommended, built)_
  - [ ] No explanation, only the choice
  - [ ] Other:

- [ ] **A132. Keys of an archived product still sign, but the page offers only products in use, so those keys can't be revoked** — built (web/src/features/integrations/Integrations.tsx:38)
  Review (security): R-3.10.3 (#a25): 'A key of an archived product still signs.' ProductIntegrations lists `useProducts()`, and GET /v1/products returns archived products only with `archived=true`. Once a product is archived, its ingest keys disappear from Settings › Integrations. An owner who learns that such a key leaked has no screen to revoke it, while the key keeps creating leads and signals through /ingest/v1/events. R-5.1.19 says the picker defaults to 'the first product in use' but not whether archived products can be chosen at all.
  - [x] Also offer archived products in the picker, marked 'archived' and after those in use (`useProducts` with archived=true), so their keys can be seen and revoked. It is the more restrictive choice and can be narrowed later. Record it in docs/assumptions/inbound.md. _(recommended, built)_
  - [ ] Keep offering only products in use (current); an archived product's keys can be revoked only through the API
  - [ ] Also offer archived products in the picker, marked 'archived' and after those in use, so their keys can be seen and revoked (no new keys, which the server refuses anyway)
  - [ ] Revoke a product's keys when it is archived (server change)
  - [ ] Other:
  <!-- review: {"file": "web/src/features/integrations/Integrations.tsx", "lens": "security", "title": "Keys of an archived product still sign, but the page offers only products in use, so those keys can't be revoked", "unit": "web-inbound"} -->

- [ ] **A133. Where does Lists go in the navigation, and which `g` letter opens it?** — built (task inbound/12 · web/src/features/shell/nav.ts; docs/SPEC.md R-5.1.2, R-5.1.5)
  The proposal adds a /lists page but says nothing about the nav. `l` is Leads; Insights may want `i` later.
  - [x] After Organisations, `g i` _(recommended, built)_
  - [ ] After Leads, `g i`
  - [ ] After Organisations, no `g` shortcut
  - [ ] Other:

- [ ] **A134. From a person's or organisation's page, which business line does a logged touch use, and can it name a list?** — built (task inbound/12 · web/src/features/lists/LogTouch.tsx; docs/SPEC.md R-5.1.21)
  touch.log needs a line, and there is no query for which lists contain a person. If they are not on the named list, the server answers 404 and the dialog shows a message.
  - [x] The switcher's line (the first line under "All lines"), changeable; a list of that line is optional, "No list" by default _(recommended, built)_
  - [ ] Always ask for the line; no list
  - [ ] Offer only the lists that contain the person (needs a new server query)
  - [ ] Other:

- [ ] **A135. Can the time of a touch be set in the dialog?** — built (task inbound/12 · web/src/features/lists/LogTouch.tsx; docs/SPEC.md R-5.1.21)
  touch.log accepts occurredAt, but the proposal's UI doesn't mention it.
  - [x] No: logged as now (the server's default) _(recommended, built)_
  - [ ] Add a date and time field
  - [ ] Other:

- [ ] **A136. Does the touch dialog offer the outreach override reason?** — built (task inbound/12 · web/src/features/lists/LogTouch.tsx; docs/SPEC.md R-5.1.21)
  Outreach rules aren't checked yet (§3.14), so an override would do nothing today.
  - [x] Not yet: it comes once the outreach-rule check exists (agents/05) _(recommended, built)_
  - [ ] Offer an optional override reason now
  - [ ] Other:

- [ ] **A137. Can members be added from a saved filter of the people list?** — built (task inbound/12 · web/src/features/lists/ListDialogs.tsx; docs/SPEC.md R-5.1.21)
  The proposal mentions it, but the people list has no saved filters.
  - [x] Not offered: members are found by name, email or domain and gathered one by one _(recommended, built)_
  - [ ] Build saved filters first
  - [ ] Other:

- [ ] **A138. Do archiving and editing a list ask first, and is editing offered?** — built (task inbound/12 · web/src/features/lists/ListsPage.tsx; docs/SPEC.md R-5.1.21)
  Archiving can be undone; prospect_list.update exists, but the brief names no edit UI.
  - [x] Archive and restore happen at once from the row menu, no confirmation; editing name, description, channel or owner is not offered yet _(recommended, built)_
  - [ ] Confirm before archiving; add an edit dialog
  - [ ] Other:

- [ ] **A139. What can a bulk action choose from?** — built (task inbound/12 · web/src/features/lists/ListPage.tsx; docs/SPEC.md R-5.1.21)
  Members load 50 at a time.
  - [x] Only the members shown (loaded pages of the current tab); sent in batches of 500 _(recommended, built)_
  - [ ] A "select all N" across every page
  - [ ] Other:

- [ ] **A140. Whom does the lead drawer's "Log touch" reach?** — built (task inbound/12 · web/src/features/leads/LeadDrawer.tsx; docs/SPEC.md R-5.1.18)
  A lead has a person, an organisation, or both.
  - [x] The lead's person, else its organisation, in the lead's line, with no list; disabled on a deleted lead or a deleted contact _(recommended, built)_
  - [ ] Ask which of the person and the organisation
  - [ ] Other:

- [ ] **A141. Who sees "Import a CSV" on the People and Organisations pages?** — built (task inbound/12 · web/src/features/contacts/ContactList.tsx; docs/SPEC.md R-5.1.10)
  The brief says "for members who may import"; import.upload needs only `data`, which every role has.
  - [x] Every member (everyone has permission `data`), importing into the line shown _(recommended, built)_
  - [ ] Owners and admins only
  - [ ] Other:

- [ ] **A142. Log touch on a contact page does nothing, with no message, when the reader has no business line or the lines fail to load** — built (web/src/features/contacts/ContactPage.tsx:96)
  Review (behaviour): The spec does not say what Log touch on a contact page shows when the reader can use no business line (or the lines cannot be read).
  - [x] Show an error at the Business line field ('You have no business line to log this in. Ask an admin to give you access to one.') and the lines query's error there; send nothing _(recommended, built)_
  - [ ] Disable the Log touch button on the contact page when the reader has no line
  - [ ] Other:
  <!-- review: {"file": "web/src/features/contacts/ContactPage.tsx", "lens": "behaviour", "title": "Log touch on a contact page does nothing, with no message, when the reader has no business line or the lines fail to load", "unit": "web-crm"} -->

- [ ] **A143. 'The switcher's line, else the first' is written three times, and only LogTouch's copy checks that the line is one the reader can use** — built (web/src/features/lists/ListDialogs.tsx:48)
  Review (duplication): R-5.1.21 says a new list starts on 'the switcher's line, else the first'. It does not say what happens when the switcher or ?line= names an archived line or one the reader cannot access.
  - [x] Fall back to the first in-use line the reader has (shared hook useStartLine, used by New list, New lead and Log touch) _(recommended, built)_
  - [ ] Keep the named line and let the server refuse it
  - [ ] Other:
  <!-- review: {"file": "web/src/features/lists/ListDialogs.tsx", "lens": "duplication", "title": "'The switcher's line, else the first' is written three times, and only LogTouch's copy checks that the line is one the reader can use", "unit": "web-inbound"} -->

- [ ] **A144. When a merge finds both records on the same prospect list, which place and status remain?** — built (task inbound/13 · server/internal/contact/merge.go (moveListMembers), server/internal/store/queries/merge.sql (CombineListMembers, DropRepeatedListMembers); docs/SPEC.md R-3.3.8 (#a144))
  A person or organisation is on a list at most once. This mirrors the rule that do_not_contact wins when relationships are combined (crm-core#a5).
  - [x] The survivor's place stays with its status, but becomes excluded (with the merged one's reason) when only the merged one was excluded; the merged one's place is removed _(recommended, built)_
  - [ ] The more advanced status wins (to_contact < contacted < replied < converted), excluded always winning
  - [ ] The survivor's place stays exactly as it is
  - [ ] Other:

- [ ] **A145. After a person merge folds the merged person's product lead into the survivor's, is the survivor's lead re-scored straight away?** — built (task inbound/13 · server/internal/contact/merge_people.go (combineProductLeads); docs/SPEC.md R-3.3.8 (#a145))
  The pql package imports contact, so contact cannot call pql.EvaluateLead without a new hook. The survivor's lead always survives, as in every other part of the merge.
  - [x] No: the survivor's lead keeps its status, score and PQL result until the product's next event evaluates it _(recommended, built)_
  - [ ] Re-evaluate the PQL rules inside the merge (would need a hook from pql into contact)
  - [ ] Keep whichever of the two leads is further along (converted or qualified) instead of always the survivor's
  - [ ] Other:

- [ ] **A146. Are people and organisations created by ingest or capture.submit exempt from the workspace's required custom fields?** — built (task inbound/13 · server/internal/contact/entry.go (FromMachine), server/internal/ingest/record.go, server/internal/capture/submit.go; docs/SPEC.md R-3.9.3, R-3.10.6 (#a146))
  The brief asks for the person case. The event creates the organisation the same way and would be refused for the same reason, so I extended the exemption to it.
  - [x] Yes, both people and organisations, whoever runs the command (capture.submit by a person or agent too); the values given are still checked, and the fields stay required of person.create, organisation.create and edits _(recommended, built)_
  - [ ] Only people (the brief's wording); required organisation fields still refuse the event
  - [ ] Only when an integration (a token or an ingest key) runs it
  - [ ] Other:

- [ ] **A147. Activities and notes of a folded product lead stay on the deleted lead, not on the survivor's lead** — built (server/internal/store/queries/merge.sql:556)
  Review (behaviour): Migration 22 lets activities and notes link to a lead. When person.merge folds the merged person's product lead into the survivor's lead (RepeatedProductLeads, then MoveLeadSignals, then MoveLeads with retire), only the folded lead's signals are moved to the survivor's lead. Activities and notes whose lead_id names the folded lead keep pointing at it, and MoveLeads deletes that lead. Example: Anna has a product lead L1 with a logged call and a pinned note. She is merged into Ben, who has lead L2 of the same product. Ben's lead L2 now holds L1's signals, but its timeline (TimelinePage and PinnedNotes with entity_type 'lead') shows none of L1's call or note. They can only be reached through a deleted lead that cannot be restored while L2 is in use (leads_person_product). R-3.3.8 says 'every reference to the merged record moves' and that the merged lead's signals name the survivor's lead. It does not say what happens to the merged lead's activities and notes, and A145 covers only re-scoring.
  - [x] Add MoveLeadActivities and MoveLeadNotes queries (UPDATE ... SET lead_id = @to_lead_id, version = version + 1 WHERE workspace_id = @workspace_id AND lead_id = @from_lead_id). Call them in combineProductLeads next to MoveLeadSignals. Extend TestPersonMergeMovesLeadsAndListMembers so the folded lead carries an activity and a note, and list the choice as an assumption next to A145 in docs/assumptions/inbound.md. _(recommended, built)_
  - [ ] Move the folded lead's activities and notes to the survivor's lead with it (lead_id = survivor's lead). Both leads are of the product's line, so the line foreign key holds
  - [ ] Leave them on the folded (deleted) lead, as built now
  - [ ] Other:
  <!-- review: {"file": "server/internal/store/queries/merge.sql", "lens": "behaviour", "title": "Activities and notes of a folded product lead stay on the deleted lead, not on the survivor's lead", "unit": "server-store"} -->

- [ ] **A148. A person merge that folds the merged person's product lead into the survivor's moves its signals but not its notes and activities, which stay on a deleted lead** — built (server/internal/contact/merge_people.go:432)
  Review (behaviour): This change makes two things possible at once: notes and activities can now be linked to a lead (activity.go Links.LeadID), and person.merge now folds a merged product lead into the survivor's (combineProductLeads). The fold re-points only the lead's signals (MoveLeadSignals). MoveLeads then deletes the merged lead. Every note and activity with lead_id = that lead keeps pointing at it. Take a team member who wrote a note 'Asked for pricing' on Anna's product lead, and planned a call there with only leadId. After Anna's duplicate is merged into the survivor, neither shows on the survivor's lead timeline, and the deleted lead cannot be reached from the drawer. Completing the planned call with `next` resolves its links, and lead.LockForLink then refuses it with 409 lead_deleted. So an open activity in someone's Today list can no longer be completed with a follow-up. R-3.3.8 says 'every reference to the merged record moves to the survivor', but it is silent on the records that name a lead the merge folds away. a145 covers only the lead's status and score.
  - [x] Re-point the folded lead's activities and notes at the survivor's lead of the product, with one UPDATE per table inside combineProductLeads (both leads are of the product's line, so the composite foreign key holds). Add them to moved.activities and moved.notes. Extend TestPersonMergeMovesLeadsAndListMembers with a note and a planned activity on the merged product lead. Record it as an assumption next to a145. _(recommended, built)_
  - [ ] Leave the notes and activities on the deleted merged lead (current behaviour)
  - [ ] Re-point them at the survivor's lead of the product, as the signals are (same line, so the composite foreign key holds), and list them in moved.activities/notes
  - [ ] Re-point them at the survivor person only (clear lead_id), losing the lead context
  - [ ] Other:
  <!-- review: {"file": "server/internal/contact/merge_people.go", "lens": "behaviour", "title": "A person merge that folds the merged person's product lead into the survivor's moves its signals but not its notes and activities, which stay on a deleted lead", "unit": "server-crm"} -->

- [ ] **A149. person.merge: notes and activities linked to a product lead it folds stay on the deleted merged lead, so the survivor's lead never shows them** — built (api/openapi.yaml:16468)
  Review (contracts): In this change, activity.create and note.create accept `leadId`, and a lead's timeline (R-3.5.6, R-3.7.9) shows the notes and activities linked to it. person.merge's contract says it "Moves everything of the merged person" and "Where both have a lead in use of a product, the survivor's stays, with the merged one's signals, and the merged one is deleted". SPEC R-3.3.8 says the same: "every reference to the merged record moves to the survivor", but it names only signals as re-pointed at the survivor's lead. In the code, combineProductLeads (server/internal/contact/merge_people.go) re-points only signals (MoveLeadSignals). MoveActivities and MoveNotes (store/queries/merge.sql:205-223) re-point only person_id and organisation_id and never touch lead_id. Example: an agent or user writes a note with only `leadId` set on person B's product lead, then B is merged into A, who has a lead of the same product. The note stays linked to B's folded lead, which is now deleted. A's lead drawer and timeline never show it, and since it has no person_id it is on no person's timeline either. It can only be reached through the deleted lead's id. An activity linked to the lead and the person does show on A's person timeline, but not on A's lead. Nothing in the spec, the decisions or assumption a145 settles whether a folded lead's notes and activities should follow its signals. Both leads are of the same product, so of the same line, and the composite FK allows re-pointing them.
  - [x] Re-point lead_id on the notes and activities of each lead in combinedLeads to the survivor's lead, in combineProductLeads next to MoveLeadSignals. Report them in moved.activities and moved.notes, update the person.merge description and the combinedLeads field doc ("their signals, notes and activities now the survivor's lead's") and SPEC R-3.3.8. Mark it assumed in docs/assumptions/inbound.md and add a regression test in merge_people_test.go with a note linked only to the merged lead. _(recommended, built)_
  - [ ] Current: a folded lead's notes and activities stay linked to the merged lead, which is deleted; only its signals move to the survivor's lead
  - [ ] Re-point the folded lead's notes and activities (lead_id) at the survivor's lead in the same merge, list them in moved.activities and moved.notes, and say so in the person.merge description and R-3.3.8
  - [ ] Other:
  <!-- review: {"file": "api/openapi.yaml", "lens": "contracts", "title": "person.merge: notes and activities linked to a product lead it folds stay on the deleted merged lead, so the survivor's lead never shows them", "unit": "api-contract"} -->

- [ ] **A150. Where does the people list show that a record is missing required fields?** — built (task inbound/14 · web/src/features/contacts/ContactList.tsx (MissingBadge); docs/SPEC.md R-5.1.10)
  The brief asks for the field to show as missing in the list, but the list has no custom-field columns. A badge next to the name, like the existing "Deleted" badge, adds no column.
  - [x] A warning badge "Missing: <field labels>" next to the name _(recommended, built)_
  - [ ] A separate "Missing" column
  - [ ] A column for each required custom field
  - [ ] Other:

- [ ] **A151. Do organisations created by ingest or capture also get the "Missing" marks?** — built (task inbound/14 · web/src/features/contacts/ContactPage.tsx, ContactList.tsx)
  The brief names people, but inbound#a146 (SPEC R-3.9.3) exempts both people and organisations from required fields when ingest or capture creates them.
  - [x] Yes: the page and list are shared by people and organisations, so both show them _(recommended, built)_
  - [ ] People only
  - [ ] Other:

- [ ] **A152. How does the edit form ask for the missing fields?** — built (task inbound/14 · web/src/features/contacts/ContactPage.tsx (EditContact))
  The server's update command does not demand fields that were never set (only a required field cannot be cleared). So the form is what asks for them: a member can't save other edits until they fill them in.
  - [x] The dialog names them in its description, and their inputs are required, so the browser asks for them before saving _(recommended, built)_
  - [ ] Only a description; saving without them is allowed
  - [ ] A separate form for just the missing fields
  - [ ] Other:

- [ ] **A153. What does GET /v1/activities?lead= return for a lead whose line the reader may not see?** — built (task inbound/14 · server/internal/app/commands.go (ActivitiesInput.Lead))
  The reader already enforces line access for every filter; the other record filters answer an empty list, not a 404.
  - [x] An empty list, as the deal= filter does _(recommended, built)_
  - [ ] 404 lead_not_found
  - [ ] Other:

- [ ] **A154. The editor asks only for missing text, url, number, date and money fields; a missing required select, multi-select or yes/no field can still be skipped on save** — built (web/src/features/contacts/ContactPage.tsx:308)
  Review (behaviour): If a record lacks a required yes/no field, the editor shows an unchecked box, which reads as 'No'. Nothing in the spec says whether saving the editor should record that 'No' or make the member choose explicitly. A152 covers only the case where the editor refuses to save while fields are missing.
  - [x] Save an untouched missing required yes/no field as false (No), which is what the box shows _(recommended, built)_
  - [ ] Count an untouched box as still missing and block the save until the member makes an explicit yes/no choice (this needs a tri-state or yes/no control)
  - [ ] Leave it unsent, so the record stays 'Missing'
  - [ ] Other:
  <!-- review: {"file": "web/src/features/contacts/ContactPage.tsx", "lens": "behaviour", "title": "The editor asks only for missing text, url, number, date and money fields; a missing required select, multi-select or yes/no field can still be skipped on save", "unit": "web-crm"} -->

- [ ] **A155. What do j and k do in the leads inbox while another tab's, filter's or search's list is still loading (the old list stays on screen meanwhile)?** — built (web/src/features/leads/LeadsPage.tsx; docs/SPEC.md R-5.1.18)
  Found by a flaky browser journey (leads.spec.ts): j pressed right after switching to Qualified was lost while the list loaded.
  - [x] Wait for the new list, then move from its start _(recommended, built)_
  - [ ] Drop the keypress
  - [ ] Move through the old rows still on screen
  - [ ] Other:

## Settled
