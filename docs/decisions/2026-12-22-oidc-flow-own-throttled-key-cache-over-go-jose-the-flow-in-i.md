---
title: 'OIDC flow: own throttled key cache over go-jose, the flow in internal/oidc, membership.join on the flow''s own layer'
date: 2026-12-22
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth]                 # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md R-4.5.24, docs/SPEC.md R-4.5.26, docs/SPEC.md R-4.5.27]
tests: [server/internal/oidc/flow_test.go, server/internal/oidc/decide_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: auth/02                # where it came from: docs/proposals/auth.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building task auth/02 (sign-in with a workspace's OIDC provider) needed three choices of structure the
proposal leaves to the build: how the provider's keys are fetched, where the flow lives, and how the
callback runs `membership.join`.

## Decision

- **Keys.** `server/internal/oidc/keys.go` keeps the provider's JSON Web Key Set itself (go-jose
  `JSONWebKeySet`, read through the public-address fetcher) and hands go-oidc a `KeySet` that only
  verifies against the kept keys. Before verifying, the flow reads the keys when there are none, when
  they are over an hour old, or when the token's key id is unknown and the last read is at least a
  minute old (R-4.5.26). Signature algorithms are those the discovery document lists and go-jose
  supports.
- **The flow lives in `server/internal/oidc`** (`flow.go`) and imports `server/internal/auth` for the
  session (`SignInWithProvider`, `LinkIdentity`, the sign-in limiter). `auth` does not import `oidc`;
  `httpapi.MountAuth` takes the flow as a parameter.
- **`membership.join`** is an `oidc` command run by crmd itself (actor `system`, permission
  `operator`) on the flow's own command layer, like `auth`'s own commands: no REST or MCP route
  exposes it. It reads the open invite in its own transaction, so the decision function does not take
  the invite as an input.

## Alternatives turned down

- **go-oidc's `RemoteKeySet`.** It refetches the key set for every token with an unknown key id (no
  rate limit, so a stream of forged tokens becomes a stream of fetches to the provider) and flattens
  fetch errors with `%v`, so the flow could not tell an unreachable provider (`oidc_unavailable`, one
  error log) from a bad token (`oidc_failed`, info).
- **The flow in `server/internal/auth`.** `auth` would then import the provider settings, discovery,
  key cache and sealing of `oidc`, and the provider code would be split over two packages; with the
  flow in `oidc` everything about the provider stays in one package and `auth` stays about sessions.
- **The invite as an input of `Decide`.** Reading it outside the transaction that accepts it would let
  two callbacks use the same invite; the decision does not depend on it (an invite changes only the
  role and access a joiner gets).
- **`membership.join` with permission `members`.** The actor is crmd itself, not an owner or admin;
  `operator` is the permission crmd's own commands use.

## Conventions taken during the build

- The Keycloak test container's TLS configuration is answered fresh by each `Keycloak.TLS()` call: an
  HTTP/2 transport adds `h2` to the configuration it is given, and a plain transport sharing it then
  speaks HTTP/1 on a connection that agreed on HTTP/2 ("malformed HTTP status code").
- Keycloak is reached through a TLS check of its own (`VerifyConnection`), not `ServerName`: Keycloak
  answers `421 Misdirected Request` when the SNI is not the Host, and its issuers name the address
  dialled.
