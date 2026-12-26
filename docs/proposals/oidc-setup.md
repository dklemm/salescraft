---
title: Set up sign-in from the deployment, and close the gaps around owners
status: proposal             # proposal | accepted | building | built | dropped
date: 2026-12-23
area: [auth, operations]
decisions: []                # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

Daniel Klemm, 2026-12-23, after testing `docs/proposals/auth.md` against Cognito by hand. He runs one
workspace on the internet, on AWS Fargate, and signs in with Cognito from the first day. Setting up a
provider in the app and then switching to it is a pain for that, and he won't switch back and forth:
"I don't want to remove the feature but equally I want a smooth way to create an initial workspace,
maybe even from deployment/env or init setting with an OIDC."

The test also showed two gaps, which he asked to close:
- An admin can change the provider's client secret in `oidc` mode and lock everyone out. Sign-in
  settings should be for owners only.
- The demo owner `owner@demo.example` was linked to the Cognito user `e2e@example.com`. "My email needs
  to be the first to sign in, not some example email": a link must be to a login with the account's own
  email, and every owner must be linked before the switch, so a pool admin can't take over an unlinked
  owner by email.

## Summary

- **Sign-in from the environment.** In self-hosting mode (`CRM_SINGLE_WORKSPACE`), a few `CRM_OIDC_*`
  variables configure the workspace's provider, and `CRM_OWNER_EMAIL` names its first owner. On start,
  crmd creates the workspace if it is missing, writes the provider and puts the workspace in `oidc`
  mode. Nobody sets a password or clicks a switch: the owner opens the site and signs in with the
  provider.
- **The environment owns the provider** while the variables are set (Q1): every start writes them
  again, so the secret is rotated in Secrets Manager and a redeploy. Settings → Sign-in shows the
  provider read-only and offers no switch. Unset the variables and it is managed in the app again.
- **Without the variables nothing changes:** the in-app setup and switch stay as built, for hosted mode
  and for anyone who wants them.
- **Owners only** set up, change and remove the provider, as well as switch the mode (Q2).
- **A link needs the same email:** linking a provider login to an account requires its verified email to
  be the account's email, for everyone (Q3).
- **Every owner linked before the switch** to `oidc` in the app, not only the owner switching.
- **`try.sh`** takes the owner's email, and can be started with a provider.
- **Effort:** four build steps, about four developer-days; the build loop takes about a day.

## Assumptions

Every point below is a question in §Q; nothing else is assumed. The variables' names follow the existing
`CRM_*` ones *(convention)*.

## Purpose fit

Section 0 of `docs/SPEC.md`: SalesCraft is self-hostable on one VPS by a small team. A team that already
runs an identity provider should get a working, safe instance from its deployment, without a manual
step after every new environment. The two gaps are security fixes to what `auth.md` built: a workspace
should never be one admin's typo, or one pool admin's new user, away from being locked out or taken
over.

## 1. Current state

- Workspaces are created only by `crmd admin create-workspace` (R-3.1.1,
  `server/internal/workspace/create.go`), which prints a one-time password link for the owner. On
  Fargate that is a one-off ECS task, and the owner then sets a password they use once.
- The provider is set in the app (`oidc_provider.set`, R-4.5.19, owners and admins); the switch is
  owners only (R-4.5.31) and needs the switching owner's identity at the issuer, not the other owners'.
- `crmd` migrates on start (`server/cmd/crmd/main.go:243`), so start-up already writes to the database.
- Config is read in `server/internal/config/config.go`; the env table is in `docs/SPEC.md` §4.
- Linking (`decideLink`, `server/internal/oidc/decide.go:197`) links whoever is signed in to the
  provider's identity, whatever its email.
- `scripts/try.sh` always creates `owner@demo.example` with a password.

## 2. Requirements and sources

- OpenID Connect Discovery 1.0 and Core 1.0, as for `auth.md`; nothing new.
- ECS passes Secrets Manager values to a container as environment variables (`secrets` in the task
  definition) **(verify)**, so the client secret need not be in the task definition in clear.

## 3. Design

### Configuration (self-hosting mode only)

| Variable | Required | Meaning |
|---|---|---|
| `CRM_OWNER_EMAIL` | with `CRM_OIDC_ISSUER` | the first owner, made when the workspace is created |
| `CRM_WORKSPACE_NAME` | no, the slug | the workspace's name when it is created |
| `CRM_OIDC_ISSUER` | turns this on | the provider's issuer, as R-4.5.19 |
| `CRM_OIDC_CLIENT_ID` | with the issuer | |
| `CRM_OIDC_CLIENT_SECRET` | no | |
| `CRM_OIDC_NAME` | no, "Single sign-on" | the button's name |
| `CRM_OIDC_ALLOWED_DOMAINS` | no, none | comma-separated, as R-4.5.19 |

Set with `CRM_BASE_DOMAIN` (hosted mode), they are refused at start: hosted workspaces stay set up in
the app. Values are checked as `oidc_provider.set` checks them, discovery included; a failure stops the
start with the reason, like any bad config.

### On start

After migrating, in one transaction with one event per change (actor `system`):
1. No workspace with the slug: create it with `CRM_OWNER_EMAIL` as owner (R-3.1.1), but print no
   password link.
2. Write the provider from the variables, marked as managed by the environment. Unchanged values write
   nothing and bump no version.
3. Set the mode to `oidc` if it isn't, ending password sessions as R-4.5.33 does.

The owner then signs in with the provider. Their account has their email and no identity, so the
existing rule signs them in and links them by email (R-4.5.27). That is the first sign-in, and it's
theirs, because only that email is an owner. Anyone else the provider admits joins as a member with
the newcomers' access.

### While the environment owns the provider

- `oidc_provider.set`, `oidc_provider.remove` and `workspace.set_sign_in_mode` refuse with `409
  sign_in_managed_by_environment`. The newcomers' business lines are still set in the app (Q4): the
  variables can't name lines that don't exist yet.
- `GET /v1/settings/sign-in` says the provider is managed by the deployment; Settings → Sign-in shows it
  read-only, with a line saying the server's configuration sets it.
- Unsetting the variables leaves the provider and mode as they are, now editable in the app. Getting
  back to passwords is then the app's switch or `crmd admin sign-in-mode`.

### Owners only

`oidc_provider.set` and `oidc_provider.remove` become owners only (`403 forbidden` for admins).
`GET /v1/settings/sign-in` stays readable by admins; the page shows them the settings read-only.

### Links and the switch

- `decideLink`: a provider email that isn't the signed-in person's email (compared case-insensitively)
  is refused, `oidc_email_mismatch`, with a message naming the email the provider sent.
- `workspace.set_sign_in_mode` to `oidc` from the app: every owner needs an identity at the issuer,
  else `409 owner_not_linked` naming them. The operator's command (R-4.5.33) keeps skipping the check.

### try.sh

`scripts/try.sh` takes `--owner-email <e>` (default `owner@demo.example`) and passes `CRM_OIDC_*` from
`deploy/try.env` when they are set there, so the demo can start straight in `oidc` mode.

## 4. Options considered

- **Revisits `auth.md` Q7 (c), turned down 2026-12-22:** "the operator, in environment variables, for
  the whole instance". It was turned down as the only way, since one instance can host several
  workspaces with different providers. Here it is an addition for self-hosting mode, where there is one
  workspace, and the in-app setup stays for everyone else.
- **A setup command instead of the environment** (`crmd admin create-workspace --oidc-issuer …`): one
  run, no env afterwards. Turned down as the recommendation: on Fargate a one-off command is an extra
  task definition and a manual step per environment, and it doesn't stop admins editing the provider
  later.
- **The environment only at creation** (Q1 b): simpler, but the secret is then rotated in the app, and
  the provider can drift from what the deployment says.
- **Matching only by identity after the switch,** never by email: safer against a pool admin, but every
  existing member must be invited again after a switch. The owner rule covers the serious case.

## 5. Tests and verification

- **Config:** table tests for every variable and combination (hosted mode refused, issuer without
  owner email refused, domains parsed), a property test that the domain list round-trips.
- **Start:** against real Postgres and Keycloak (the testcontainers helpers from `auth.md`): a fresh
  database starts with the workspace, owner, provider and `oidc` mode; a second start changes nothing
  and writes no event; a changed secret writes one; an existing password workspace is switched.
- **Managed:** set, remove and switch refused with the new code; newcomers' lines still change.
- **Owners only:** an admin's set and remove are `403`; a cross-tenant test as for every command.
- **Links:** `decideLink` property test that a link succeeds only when the emails match.
- **Switch:** refused while any owner is unlinked, naming them; the operator's command still works.
- **Browser journey:** a deployment started from the variables, where the owner opens the site, signs in
  with Keycloak and is the owner; Settings → Sign-in is read-only.
- **Manual:** Daniel's Fargate deployment with Cognito.

## 6. Build steps

| # | Step | Estimate |
|---|---|---|
| 1 | Owners only for the provider; links need the same email; every owner linked before the app's switch (server, spec) | 1 day |
| 2 | `CRM_OWNER_EMAIL`, `CRM_WORKSPACE_NAME`, `CRM_OIDC_*`: config, start-up creation and sync, managed provider refusals, the settings answer (server, spec, `deploy/README.md`) | 1.5 days |
| 3 | Web: Settings → Sign-in read-only when managed, and for admins; the new refusals' messages, in every locale | 1 day |
| 4 | `try.sh --owner-email` and provider variables; the browser journey from the variables | 0.5 day |

Estimates are a developer's days.

## Q. Questions for the user

1. **What does the environment own?**
   - (a) The provider, as long as the variables are set: every start writes them, the app shows them
     read-only and can't switch *(recommended)*.
   - (b) Only the first start: it creates the workspace and provider, which are then managed in the app.
2. **Who sets up the provider in the app?**
   - (a) Owners only, as for the switch *(recommended)*.
   - (b) Owners and admins, as built.
3. **Linking needs the same email: for whom?**
   - (a) Everyone who links *(recommended)*.
   - (b) Owners only.
4. **The newcomers' business lines when the environment owns the provider.**
   - (a) Set in the app by owners *(recommended)*: lines are data, made after the workspace.
   - (b) Not settable: newcomers always get none, and owners give lines one by one.

## Q-a. Answers

## Built
