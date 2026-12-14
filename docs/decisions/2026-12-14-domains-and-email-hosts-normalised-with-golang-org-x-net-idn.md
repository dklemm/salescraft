---
title: Domains and email hosts normalised with golang.org/x/net/idna; countries kept as a data table
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm]                  # one or two of the spec's areas, e.g. invoicing
spec: ['§3.3', '§4.4']       # the docs/SPEC.md section(s)
tests: [server/internal/contact/normalise_fuzz_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/04            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task crm-core/04 normalises what dedupe compares and the outreach rules read: email addresses, domains
and countries (docs/proposals/crm-core.md §2: "IDNA 2008, UTS #46 via golang.org/x/net/idna, already in
the module graph"; "ISO 3166-1 alpha-2 ... (verify) the list before step 4").

## Decision

- Domains and the host of an email address go through `idna.Lookup.ToASCII` (UTS #46 mapping for
  lookup, STD3 rules, hyphen and bidi checks), then a check of our own: at least two LDH labels of 1-63
  bytes, at most 253 bytes, a top-level label that is not all digits. An address is parsed with
  `net/mail` and must be a single bare address; its local part is lower-cased (and must still parse).
- `golang.org/x/net` was already required by the server module (v0.64.0, indirect, through gRPC and
  OpenTelemetry); `internal/contact` now imports it directly. Its licence is BSD-3-Clause and it is
  maintained by the Go team. `server/go.mod` still marks it `// indirect`: `go mod tidy` moves it to the
  direct block; that file is outside this task's paths, so the next task that touches `go.mod` tidies it
  (building and vetting are unaffected).
- Countries are the 249 officially assigned ISO 3166-1 alpha-2 codes as a sorted Go list in
  `internal/contact/countries.go`, checked by binary search; names come from `Intl.DisplayNames` in the
  web app. The test pins the count and order.
- Every normaliser is idempotent (normalising its output gives it back), which the fuzz tests check.

## Alternatives turned down

- **A hand-written Punycode encoder:** RFC 3492 alone is small, but without the UTS #46 mapping
  (`ＥＸＡＭＰＬＥ．ｃｏｍ`, case folding, disallowed code points) two spellings of one domain would not
  dedupe; x/net/idna is the maintained implementation.
- **`golang.org/x/text/language` for countries:** its regions include CLDR's non-ISO and user-assigned
  codes (e.g. XK) and macro-regions; the outreach rules need exactly the ISO list, as data.
- **Leaving IDNs as Unicode (U-labels):** the same domain entered as `bücher.example` and
  `xn--bcher-kva.example` would be two organisations.
