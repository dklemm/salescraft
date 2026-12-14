---
title: 'Session key: at least 32 random bytes, base64'
date: 2026-12-14
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: 'foundation#a3'        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Assumption A3 of docs/assumptions/foundation.md. Wille Faler, 2026-12-14: "no idea, what you recommend";
the agent recommended the built option, and Wille agreed ("ok on all").

## Decision

`CRM_SESSION_KEY` is at least 32 random bytes, base64-encoded (standard or URL alphabet, padded or not),
e.g. `openssl rand -base64 32`.

## Alternatives turned down

- **Hex-encoded 32 bytes:** works, but base64 is what common tools print and is shorter.
- **Any string of 32 or more characters:** lets people use guessable passphrases.
