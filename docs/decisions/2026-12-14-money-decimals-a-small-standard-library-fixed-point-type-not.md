---
title: 'Money decimals: a small standard-library fixed-point type, not apd'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [crm]                  # one or two of the spec's areas, e.g. invoicing
spec: ["§4.4"]               # the docs/SPEC.md section(s)
tests: [server/internal/money/money_test.go, server/internal/money/money_property_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: crm-core/01            # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

docs/proposals/crm-core.md §3.2 left the decimal type for rates and units open: "*(convention)*
`github.com/cockroachdb/apd/v3` or a small fixed-point type, chosen in step 1 with a decision".

## Decision

`server/internal/money` has its own `Decimal`: an int64 coefficient and a scale of 0 to 18 digits
(about 18 significant digits), read from and written as plain decimal text ("8.50", a JSON string, never
a JSON number), keeping the scale it was written with; `Cmp` compares values. Arithmetic on money is
`MulRound(minor, factor)` (half to even, computed exactly with `math/big`), `MulInt` and `AddMinor`; every
result outside int64 is `ErrOutOfRange` (code `amount_out_of_range`), never wrapped round. The package
depends on the standard library only, so it stays pure and the command layer's errors stay out of it;
callers map its errors to problems.

## Alternatives turned down

- **`github.com/cockroachdb/apd/v3`:** arbitrary-precision and well maintained (Apache-2.0), but a
  dependency (E6) for what the CRM needs: multiply minor units by a rate, units or a percentage and round
  once. Its contexts, conditions and rounding modes are more surface than the deal value rules use, and
  its JSON form would need wrapping anyway to stay a string.
- **`github.com/shopspring/decimal`:** popular, but its JSON marshals as a string or number by a global
  switch, and its division and rounding defaults are package globals; turned down for the same reason
  as apd plus the global state.
- **`math/big.Rat` throughout:** exact, but no fixed scale to keep ("8.50" stays "8.50") and an
  unbounded size from client input.

Revisit if a later feature needs more than 18 significant digits or division (FX conversion, D15).
