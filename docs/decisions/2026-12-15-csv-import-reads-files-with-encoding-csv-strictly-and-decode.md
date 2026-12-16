---
title: CSV import reads files with encoding/csv strictly and decodes Windows-1252 and UTF-16 by hand
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound]              # one or two of the spec's areas, e.g. invoicing
spec: [R-3.9.7]                     # the docs/SPEC.md section(s)
tests: [server/internal/csvimport/sniff_test.go]                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/09             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/09: `Sniff` detects the encoding (UTF-8 with or without BOM, or Windows-1252; spreadsheet exports also come as UTF-16) and the delimiter of the files people export from spreadsheets and other CRMs.

## Decision

`Sniff` decodes UTF-16 (by its BOM, with `unicode/utf16`) and Windows-1252 (a 32-entry table for 0x80-0x9F, the rest Latin-1) itself, then reads the text with the standard `encoding/csv` reader in strict mode (no `LazyQuotes`), trying `,` `;` and tab over the first 50 records. A file whose quotes break RFC 4180 is refused whole with the line it fails on. `FuzzSniff` and `FuzzParseRoundTrip` pin it.

## Alternatives turned down

- `golang.org/x/text/encoding/charmap` and `unicode`: a second dependency surface (the module is in go.mod already, but only for its language tables) for two small, fixed decodings that a table and the standard library cover.
- `LazyQuotes`: it reads a stray quote as data, so a broken export imports shifted, wrong cells silently; a refusal naming the line lets the person fix the file.
- A third-party CSV sniffer: none is maintained that covers the encodings; the scoring is 40 lines.
