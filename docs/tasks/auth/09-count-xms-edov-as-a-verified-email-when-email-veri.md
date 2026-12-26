---
title: Count xms_edov as a verified email when email_verified is absent (Microsoft Entra ID)
proposal: docs/proposals/auth.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oidc/, deploy/README.md, README.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/06]        # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §4.5]    # the docs/SPEC.md section(s)
acceptance: [server/internal/oidc/checktoken_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-22T22:17:08.736Z'
base: 2d9a091082d414622852cd62c71b063aa1aa1401
built: '2026-12-22T22:33:00.470Z'
built-tree: ada2ac3d24eca76d65ed859db88d94f515161970
units: [infra, public-docs, server-core]
blocked-by:
---

## Brief

Rests on docs/decisions/2026-12-22-an-id-token-without-email-verified-counts-its-email-as-verif.md
(Daniel Klemm) and docs/SPEC.md R-4.5.25.

- **Claims** (`server/internal/oidc/flow.go`, `tokenClaims` and the `Claims` it returns): read
  `xms_edov` beside `email_verified`, accepting `true` or the string `"true"` as `email_verified` does
  (a11). The email counts as verified when `email_verified` is true, or when the token has **no**
  `email_verified` claim and `xms_edov` is true. An `email_verified` that is present and not true
  (`false`, `"false"`, anything else) means unverified, whatever `xms_edov` says. No issuer check.
  Nothing else in the decision rules (`decide.go`) changes: they keep reading `Claims.EmailVerified`.
- **Spec:** extend the sentence at the end of R-4.5.25 ("An `email_verified` of `true` or the string
  `"true"` counts as verified …") with the `xms_edov` rule, citing the decision. `docs/` is not in this
  task's `owns`, as for the other auth tasks; update it anyway.
- **Docs** (`deploy/README.md`, the providers list in section 2): replace the "Microsoft Entra ID does
  not work yet" bullet with setup notes in the style of the Google bullet: an app registration (*Microsoft
  Entra admin center → App registrations*), the redirect URI as a *Web* platform redirect, a client
  secret under *Certificates & secrets*, the issuer `https://login.microsoftonline.com/<tenant id>/v2.0`,
  and under *Token configuration* the optional ID-token claims `email` and `xms_edov`. Say it is from
  Microsoft's documentation and not yet tried, with today's date, as the Google bullet does. A
  multi-tenant (`common`/`organizations`) issuer is out of scope: say only a single tenant's issuer
  works.
- **README** (`README.md`, "Sign in with your identity provider"): replace "Microsoft Entra ID doesn't
  work yet, because it sends no `email_verified`" with a sentence saying Entra ID works through its
  `xms_edov` claim but is not yet tried, as `deploy/README.md` will say, keeping the link to it.

## Tests

`server/internal/oidc/checktoken_test.go`: table cases for a signed token with
- `xms_edov: true` and no `email_verified` → verified (fails before the change: the Entra ID case);
- `xms_edov: "true"` and no `email_verified` → verified;
- `email_verified: false` and `xms_edov: true` → unverified;
- `xms_edov: false`, and neither claim → unverified;
- `email_verified: true` without `xms_edov` → verified (unchanged).
Add a rapid property test over the two claims (each absent, true, "true", false, "false" or another
value) asserting the rule in the Brief, if the file's existing style makes that cheap.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `email_verified` and `xms_edov` are read as raw JSON, so an absent claim is told apart from one that
  is there; an `email_verified: null` counts as present and not true, so unverified whatever
  `xms_edov` says (reported as an assumption: the brief names only "no `email_verified` claim").
- The deploy README's step 3 ("Their email address must be verified") also names `xms_edov` now.
