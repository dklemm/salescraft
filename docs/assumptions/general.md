# Assumptions: questions no proposal owns

Questions about code no proposal's task changed (found by the review loop).

<!-- Questions the spec didn't settle while the code they concern was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. The redacted output for replays (EventResult) is not documented in SPEC §3.12** — built (docs/SPEC.md:204)
  Review (contracts): Spec §3.12 says a replay under an Idempotency-Key gets the first result again, but does not say what happens when that output holds a secret (a token, an invite link). The code built returns the output with the secret removed. This is now recorded as docs/assumptions/foundation.md#a17, and SPEC §3.12 marks it as assumed.
  - [x] No: the event and the key keep the output with its secrets removed (EventResult). The caller gets the secret once, and a replay returns the kept form. _(recommended, built)_
  - [ ] Yes: the key's stored result keeps the full output, encrypted, for its 24 hours.
  - [ ] Other:
  <!-- review: {"file": "docs/SPEC.md", "lens": "contracts", "title": "The redacted output for replays (EventResult) is not documented in SPEC \u00a73.12", "unit": null} -->

- [ ] **A2. New deal.update and deal.lose refusals are in the code and the OpenAPI text but not in the spec** — built (docs/SPEC.md:372)
  Review (contracts): The spec did not say what deal.update does with the amounts held when the currency changes to one with a different number of decimal places, or whether it keeps an archived product the deal already holds. The code refuses the first and keeps the second. Both are now listed as A72 and A73 in docs/assumptions/crm-core.md and marked assumed in R-3.6.2.
  - [x] Refuse a currency change with a different number of decimal places while amounts are held, unless motion is given; keep the product the deal already holds even if archived _(recommended, built)_
  - [ ] Keep the stored minor units on a currency change; refuse any archived product on update
  - [ ] Convert the minor units to the new scale
  - [ ] Other:
  <!-- review: {"file": "docs/SPEC.md", "lens": "contracts", "title": "New deal.update and deal.lose refusals are in the code and the OpenAPI text but not in the spec", "unit": null} -->

- [ ] **A3. Spec still says shortcuts stop only in input, textarea, select or editable content; the fix also stops them in ARIA combobox, textbox, searchbox and spinbutton widgets** — built (docs/SPEC.md:737)
  Review (contracts): The proposal says shortcuts never act 'while typing' but names no widgets; whether a focused ARIA combobox (our Select's trigger button), textbox, searchbox or spinbutton counts as typing is not settled.
  - [x] Yes: input, textarea, select, editable content and ARIA combobox, textbox, searchbox and spinbutton widgets all count as typing _(recommended, built)_
  - [ ] Only native input, textarea, select and editable content count; a focused Select button lets shortcuts through
  - [ ] Other:
  <!-- review: {"file": "docs/SPEC.md", "lens": "contracts", "title": "Spec still says shortcuts stop only in input, textarea, select or editable content; the fix also stops them in ARIA combobox, textbox, searchbox and spinbutton widgets", "unit": null} -->

- [ ] **A4. R-3.7.4 does not describe the new fallback for an inherited assignee who lost line access** — built (docs/SPEC.md:471)
  Review (contracts): When activity.complete schedules a next activity and the completed activity's assignee may no longer be assigned to its line (lost line access, or left), what assignee does the next activity get? The spec and proposal do not settle this.
  - [x] Fall back as on create (the person completing it, or none when an agent completes it); naming that assignee explicitly is still refused _(recommended, built)_
  - [ ] Refuse the command with owner_no_line_access
  - [ ] Keep the previous assignee regardless of line access
  - [ ] Other:
  <!-- review: {"file": "docs/SPEC.md", "lens": "contracts", "title": "R-3.7.4 does not describe the new fallback for an inherited assignee who lost line access", "unit": null} -->

- [ ] **A5. The assumption that both labels taken gives 409 activity_type_label_taken was built in code but not added to R-3.11.4** — built (docs/SPEC.md:766)
  Review (contracts): R-3.11.4 says what label touch.log gives a registered type when another type has the label, but not what happens when types in use already have both labels it could use (review question server-inbound#5). It is now recorded as docs/assumptions/inbound.md#a36.
  - [x] Refuse the touch with 409 activity_type_label_taken and write nothing; an admin renames or archives one of the clashing types _(recommended, built)_
  - [ ] Register the type under a further label (e.g. '<label> (<key>) 2')
  - [ ] Log the touch without registering a type
  - [ ] Other:
  <!-- review: {"file": "docs/SPEC.md", "lens": "contracts", "title": "The assumption that both labels taken gives 409 activity_type_label_taken was built in code but not added to R-3.11.4", "unit": null} -->

- [ ] **A6. Spec R-3.13.10 not updated for the new busy outcome, 429, encoded-size cap and default pool size** — built (docs/SPEC.md:1535)
  Review (contracts): The proposal bounds each query (timeout, rows) but does not say how many queries may run at once, how long a GET query string may be, or how big the connection pool is. The spec text added for these is marked assumed (docs/assumptions/agents.md#a64).
  - [x] A quarter of the pool (default 16 unless pool_max_conns is set) runs queries at once, half of that per workspace; no free slot within 250 ms gives 429 too_many_attempts (outcome busy); SQL and parameters capped at 262,144 bytes percent-encoded (422 invalid_input) within a 1 MiB request head _(recommended, built)_
  - [ ] No concurrency limit: queries wait for a pool connection
  - [ ] Other:
  <!-- review: {"file": "docs/SPEC.md", "lens": "contracts", "title": "Spec R-3.13.10 not updated for the new busy outcome, 429, encoded-size cap and default pool size", "unit": null} -->

- [ ] **A7. R-4.5.27 claims one workspace's provider cannot enrol another workspace's people, but the same workspace's admins can create the invite that lets it** — built (docs/SPEC.md:2691)
  Review (behaviour): docs/assumptions/auth.md has no A19 entry yet, though SPEC R-4.5.27 and Decide already cite #a19, so the limit could not be added to an existing entry; it is recorded here for the loop to list or merge into A19. A user of other workspaces joins a workspace through its provider by email only when that workspace has an open invite for the email. The invite is created by the same admins who set up the provider, and the person does not have to accept it. So the invite does not prove the person holds the mailbox: B's admins can still enrol A's user by inviting their email and asserting it at B's provider.
  - [x] An open invite here for the email is enough (the invite need not be accepted); membership.join checks it again in its own transaction _(recommended, built)_
  - [ ] Require proof of the mailbox: the person accepts the invite by email first, or links the identity from a signed-in session
  - [ ] Never let a provider enrol an existing user of other workspaces by email; they link from a session only
  - [ ] Other:
  <!-- review: {"file": "docs/SPEC.md", "lens": "behaviour", "title": "R-4.5.27 claims one workspace's provider cannot enrol another workspace's people, but the same workspace's admins can create the invite that lets it", "unit": null} -->

## Settled
