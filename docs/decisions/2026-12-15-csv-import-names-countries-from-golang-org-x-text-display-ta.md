---
title: CSV import names countries from golang.org/x/text display tables
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.9.9]                     # the docs/SPEC.md section(s)
tests: [server/internal/csvimport/plan_test.go (TestParseCountry)]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/09             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/09: a country cell holds a code or a name in the exporter's language ("Deutschland", "Suisse", "Storbritannien"); `invalid_country` is a row error.

## Decision

`ParseCountry` reads alpha-2 codes (as `contact.NormaliseCountry`), alpha-3 codes (`language.ParseRegion`) and names in the 12 locales' languages (en, de, fr, es, it, sv, fi, nb, da, nl) from `golang.org/x/text/language/display`, plus each region's own name and a small table of common short forms in data (`USA`, `UK`, …). Names are compared folded (lower case, accents and punctuation removed); a name two countries share is dropped. golang.org/x/text is already required by server/go.mod (marked indirect until `go mod tidy` runs in a task that owns go.mod).

## Alternatives turned down

- A hand-written name table: thousands of entries to keep correct in 10 languages.
- Codes only: most exports name countries, so most rows would fail.
- CLDR data embedded ourselves: what x/text already ships, generated from CLDR.
