---
title: Bearer tokens authenticate commands through a prefix chain in httpapi; queries stay session-only
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [inbound, architecture] # one or two of the spec's areas, e.g. invoicing
spec: [§3.9, §4.5]           # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/bearer_test.go, server/internal/app/capture_test.go, server/internal/capture/capture_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: inbound/04             # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task inbound/04 builds capture tokens: `Authorization: Bearer crmc_…` must authenticate
`capture.submit` (docs/proposals/inbound.md §3 "Capture": "The httpapi authenticator becomes a chain: a
bearer token is looked up by prefix (`crmc_` here; the `agents` proposal adds its own prefix)"), limited
per token (60 a minute, burst 20). The task may not touch `server/cmd/crmd`.

## Decision

- `httpapi.WithBearers(next, now, bearers...)` wraps the session authenticator of the command routes.
  Each `httpapi.Bearer` is a prefix, a verifier `(ctx, workspace, token) → command.Actor` and a `Rate`.
  A request with an `Authorization` header is authenticated by it alone (malformed, two headers, an
  unknown prefix or a refused token: `401 unauthenticated`), needs no CSRF token and ignores cookies;
  a request without one goes to the session. The agents proposal adds its `crm_at_` tokens as another
  `Bearer`.
- Only the command routes take bearer tokens. Queries (`GET /v1/...`) and sign-in keep the session
  authenticator: readers do not apply an integration's scope (the scope is a command-layer check), so a
  capture token on a query would read the line's leads.
- The per-credential rate is an in-memory token bucket in httpapi (`Rate{PerMinute, Burst}`), keyed by
  workspace and actor id, counted only after the token verifies. Over it: `429 too_many_attempts` with
  `Retry-After`, carried by `httpapi.RetryAfterError`, which `writeError` turns into the header.
- `capture.Authenticator.Verify` (package capture) parses the token, looks it up by SHA-256 in the
  request's tenant transaction, refuses revoked and expired tokens alike, writes `last_used_at` at most
  every 5 minutes, and answers the integration actor (scope `capture.submit`).
- `App.MountAPI` reads the token store from its options: `app.WithStore(st)`, which `app.WithIngest`
  also sets, so `crmd serve` (which passes `WithIngest(st, …)` already) takes capture tokens without a
  change in `server/cmd/crmd`. Without a store, bearer requests are 401.
- `crm_capture_total{result}` is counted by a Runner wrapper in package app around the command layer
  for the REST mount.

## Alternatives turned down

- Bearer tokens on queries too: turned down until readers apply an integration's scope; capture
  tokens need no reads.
- `golang.org/x/time/rate` for the bucket: a new dependency for some 40 lines; turned down (E1).
- `auth.Limiter` (fixed windows): it has no burst, so "60 a minute, burst 20" cannot be expressed.
- A middleware instead of an Authenticator: the command handler already authenticates through
  `httpapi.Authenticator`; a chain of them keeps one place that decides who the actor is.
- A new `app` option that `crmd serve` passes: needs `server/cmd/crmd`, outside the task; `WithIngest`
  already hands MountAPI the store.

## Conventions taken during the build

- `ParseBearer` takes the scheme in any case and RFC 6750 b64token characters; headers over 512 bytes
  are no token.
- The 429 is listed on every command in the contract, since any bearer-authenticated command may be
  limited.
