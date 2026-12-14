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

## Settled
