# Assumptions: Sign in with an OpenID Connect provider instead of passwords

Proposal: [docs/proposals/auth.md](../proposals/auth.md) · its tasks: `discipline tasks list --proposal auth`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. Which addresses does CRM_OIDC_PRIVATE_ISSUERS=on let crmd reach?** — built (task auth/01 · server/internal/publicfetch/fetch.go (PrivateAddress); docs/SPEC.md R-4.5.22 (a1))
  The proposal says 'a provider on a private network'. Link-local stays refused because the cloud metadata service lives there.
  - [x] Private networks (RFC 1918, unique local IPv6), the shared address space 100.64.0.0/10 and loopback; never link-local (169.254.169.254 metadata), multicast or other special blocks _(recommended, built)_
  - [ ] Every address
  - [ ] Private networks only, without loopback or 100.64.0.0/10
  - [ ] Other:

- [ ] **A2. Does oidc_provider.set replace the whole provider, so an omitted allowedDomains or newcomerAccess becomes 'none'?** — built (task auth/01 · server/internal/oidc/provider.go (SetProviderInput); docs/SPEC.md R-4.5.19 (a2))
  The brief settles 'omitted keeps' only for clientSecret.
  - [x] Yes, the whole provider is replaced; only an omitted clientSecret keeps the stored value _(recommended, built)_
  - [ ] An omitted field keeps the stored value
  - [ ] Other:

- [ ] **A3. How are allowed email domains normalised?** — built (task auth/01 · server/internal/oidc/provider.go (normaliseDomains); docs/SPEC.md R-4.5.19 (a3))
  The brief says only 'lower-cased and validated'.
  - [x] As organisation domains are (contact.NormaliseDomain): lower case, IDN as A-label, a leading www. dropped; addresses and URLs refused _(recommended, built)_
  - [ ] Lower case only, exactly as typed, no www. stripping or IDN mapping
  - [ ] Other:

- [ ] **A4. What are the limits of the provider's fields?** — built (task auth/01 · server/internal/oidc/provider.go, server/migrations/00031_oidc_providers.sql; docs/SPEC.md R-4.5.19 (a4))
  Only the display name's length is settled by the proposal.
  - [x] Display name 1-60 (given); issuer up to 2048; client id up to 255; client secret up to 512 without control characters; up to 50 domains; up to 100 newcomer lines; discovery documents up to 64 KiB _(recommended, built)_
  - [ ] Other limits
  - [ ] Other:

- [ ] **A5. In oidc mode, what can still change besides issuer and clientId?** — built (task auth/01 · server/internal/oidc/provider.go (set); docs/SPEC.md R-4.5.19 (a5))
  The brief refuses only issuer and clientId changes. A secret must stay changeable so it can be re-entered after a CRM_SESSION_KEY change.
  - [x] Name, secret (setting a new one or clearing it), domains and newcomer lines all change _(recommended, built)_
  - [ ] Clearing the client secret is also refused with 409 sign_in_mode_oidc
  - [ ] Other:

- [ ] **A6. What does secretReadable say when no secret is stored?** — built (task auth/01 · server/internal/oidc/provider.go (providerFrom); docs/SPEC.md R-4.5.21 (a6))
  The brief defines it only as 'false when it no longer opens under the current key'.
  - [x] false: the server can read a secret only when one is stored and it opens _(recommended, built)_
  - [ ] true: there is nothing unreadable
  - [ ] Other:

- [ ] **A7. What does oidc_provider.set's event record about the secret?** — built (task auth/01 · server/internal/oidc/provider.go (EventArguments); docs/SPEC.md R-4.5.21 (a7))
  Events must never hold the secret, but recording that it changed is a useful audit trail.
  - [x] clientSecret: "kept" | "set" | "cleared" _(recommended, built)_
  - [ ] Nothing about the secret at all
  - [ ] Other:

- [ ] **A8. How does GET /v1/auth/methods show a workspace without a provider, and does it name the provider in password mode?** — built (task auth/01 · server/internal/auth/methods.go; docs/SPEC.md R-4.5.23 (a8))
  The brief writes `oidc: {displayName} | null`. Huma panics on nullable for a $ref field, and the codebase's convention is absent. The settings query's `provider` is likewise absent when there is none.
  - [x] oidc absent (not null), and named whenever a provider is set, in either mode _(recommended, built)_
  - [ ] oidc: null (needs a hand-written schema, since huma cannot describe a nullable object), and only in oidc mode
  - [ ] Other:

## Settled
