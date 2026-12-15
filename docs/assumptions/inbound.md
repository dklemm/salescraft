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

## Settled
