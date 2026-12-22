---
title: 'The public-address fetcher is a package of its own, used by OAuth and OIDC'
date: 2026-12-22
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [auth]                 # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.5, docs/SPEC.md R-3.13.13]
tests: [server/internal/publicfetch/fetch_test.go, server/internal/oauth/cimd_test.go, server/internal/oidc/provider_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: auth/01                # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building auth/01: a workspace admin names an OpenID Connect issuer, and crmd fetches its discovery
document (and, in auth/02, its keys). That is the same server-side request forgery surface as a Client
ID Metadata Document (docs/decisions/2026-12-16-client-id-metadata-documents-are-fetched-with-the-address-ch.md),
and docs/proposals/auth.md §3.3 item 6 asks for the same fetcher.

## Decision

- `server/internal/publicfetch` holds the client: `NewClient(maxBody, opts...)` is an `http.Client` whose
  dialer checks the address it connects to (`PublicAddress`, after name resolution), with no proxy, no
  redirects (answered as they are), a 5-second timeout (`Timeout`) on connecting, the handshake, the
  answer's head and the whole fetch, and a body limit in its transport: reading past `maxBody` bytes fails
  with `ErrTooLarge`. Options: `WithAddressCheck`, `WithTLSConfig`, `WithPrivateAddresses`.
- The body limit sits in the transport, not in each caller, because go-oidc reads the discovery document
  and the key set itself (`io.ReadAll`): a caller cannot bound what it never reads.
- `internal/oauth` builds its Fetcher on it (`MaxDocument`, 16 KiB) and keeps its document rules and
  cache; its options pass client options through (`WithClientOptions`).
- `internal/oidc` reads providers with go-oidc (`oidc.NewProvider` under `oidc.ClientContext` with this
  client; documents and key sets up to 64 KiB) and keeps each provider an hour in memory.
- `WithPrivateAddresses` (CRM_OIDC_PRIVATE_ISSUERS=on) adds private networks, the shared address space
  (100.64.0.0/10) and loopback, never link-local addresses (the cloud metadata service), multicast or the
  other special-purpose blocks (docs/assumptions/auth.md#a1).
- `oidc_provider.set` reads the discovery document before it takes any lock, so a slow provider holds
  the command's connection but never the workspace's row.

## Alternatives turned down

- **A second copy of the dialer in `internal/oidc`:** two copies of a security check drift apart.
- **Limits in each caller (`io.LimitReader`), as `internal/oauth` had:** go-oidc reads the bodies
  itself, so the discovery document and the keys would have no limit.
- **Allowing every address when private issuers are on:** the metadata service at 169.254.169.254 is the
  classic target, and no office identity provider lives on a link-local address.
- **Fetching the discovery document after locking the workspace:** a provider that answers in 5 seconds
  would hold up every other change to the workspace for as long.
