---
title: 'Commands accept only a JSON body: other content types are 415 unsupported_media_type'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: ["5.3"]                # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/commands_test.go]  # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/03          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Review of task foundation/03 (finding server-core#5): the REST adapter decoded any body as JSON,
whatever its `Content-Type`. A page on another origin can send `text/plain` or form bodies without a
CORS preflight, with the browser's cookies; once cookie sessions land (foundation/05) the CSRF token
would be the only barrier. The OpenAPI document already declares only `application/json`.

## Decision

- `POST /v1/commands/<name>` runs only when `Content-Type` is `application/json` or an
  `application/*+json` type (parameters such as `charset` allowed, case ignored). Anything else, a
  missing `Content-Type` included (also for an empty body), is refused before the body is read with
  `415 unsupported_media_type`, a problem+json body, logged below error level like every expected
  outcome. Secure by default (E7): defence in depth beside the CSRF token and SameSite cookies, which
  do not separate workspaces on sibling subdomains of the base domain.
- The generated OpenAPI document lists the 415 response on every command.

## Alternatives turned down

- **Accept a missing `Content-Type` for an empty body:** a body-less cross-site POST needs no
  preflight either, and every generated client sends the header; it can be loosened later.
- **Rely on the CSRF token alone:** one barrier where a cheap second one exists.
