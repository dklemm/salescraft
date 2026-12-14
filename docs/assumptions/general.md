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

## Settled
