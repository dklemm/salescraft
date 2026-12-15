---
title: Search ranks with pg_trgm word similarity and one SQL scoring function
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm]
spec: ["3.3", "4.4"]
tests: [server/internal/search/search_test.go, server/internal/search/scope_property_test.go, server/internal/search/term_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/07
---

## Trigger

Task crm-core/07 builds `GET /v1/search` (R-3.3.9): typo-tolerant search over names, emails, phones,
domains and deal titles with `pg_trgm`, as the proposal chose (docs/proposals/crm-core.md §4, over
full text search and an external engine).

## Decision

- Migration 10 creates `pg_trgm` and GIN trigram indexes on the lower-cased names and titles, emails,
  domains and the digits of phone numbers (`app_phone_digits`, an immutable SQL function).
- A record matches when the lower-cased term is near a word of a field (`<%`, word similarity) or a
  substring of it (`LIKE '%term%'`, escaped); both use the trigram indexes. The reader sets
  `pg_trgm.word_similarity_threshold` to 0.3 for its transaction only (`set_config(..., true)`), since
  the default 0.6 misses a transposed short name ("jonh" for "John").
- One SQL function, `app_search_score(field, q)`, ranks a match: word similarity plus similarity to the
  whole field (the closer of two near matches first), plus 3 for an equal field, 2 for a prefix, 1 for a
  word's start, 0.5 for a substring. A person or organisation takes the best score of its fields.
- One query per kind (people, organisations, deals), each at most 5 rows; deals filtered by line in SQL.

## Alternatives turned down

- Full text search (`tsvector`): stems words, does not forgive misspellings of names and addresses.
- `similarity` (`%`) on the whole field as the match: a short term against a long name scores low, so
  "acme" would miss "Acme Corporation" unless the threshold is so low that noise floods in.
- `fuzzystrmatch` (Levenshtein) for ranking: a second extension for a small gain over the similarity
  tie-break.
- Ranking in Go after reading every match: the limit then has to be applied after a read of unbounded
  size.

## Conventions taken during the build

- A term counts as a phone number when it holds only digits, spaces and `+ - . / ( )`, with at least
  3 digits.
