---
title: 'Switching a workspace''s sign-in mode, passwords refused in oidc mode, operator switch back'
proposal: docs/proposals/auth.md
status: ready                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oidc/, server/internal/auth/, server/internal/workspace/, server/internal/httpapi/, server/internal/app/, server/internal/store/, server/cmd/crmd/, api/, web/src/api/generated/, server/internal/mcp/catalogue.go, server/internal/command/policy.go] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/02]        # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [docs/SPEC.md §4.5, docs/SPEC.md §2, docs/SPEC.md R-3.1.1] # the docs/SPEC.md section(s)
acceptance: [server/internal/oidc/mode_test.go, server/cmd/crmd/admin_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
---

## Brief

Build step 3 of docs/proposals/auth.md (§3.2 `workspace.set_sign_in_mode`, `crmd admin
sign-in-mode`; Summary "Passwords are off in `oidc` mode").

- **`workspace.set_sign_in_mode`** (`mode`; If-Match on the workspace): owners only (`403 forbidden`
  for admins, members, agents). To `oidc`: needs a provider (`409 oidc_not_configured`) and an
  identity of the acting owner at this provider's issuer (`409 owner_not_linked`); deletes every
  password session of the workspace except the acting one, in the transaction. To `password`: always
  allowed. The event records the mode.
- **Passwords refused in `oidc` mode**, `403 password_signin_disabled`: `POST /v1/auth/login`,
  `POST /v1/auth/invites/accept`, `POST /v1/auth/password-reset/request` (still `202`, but sends
  nothing for this workspace's host) and `/confirm`. Password sessions stop authenticating in that
  workspace. Passwords are not deleted: the user may use them in another workspace.
- **`crmd admin sign-in-mode --workspace <slug> password|oidc`** (operator; `oidc` with the same
  provider check but no owner identity needed): actor `system`, one event; an unknown slug status 1.
- Run `make gen`.

Rests on docs/proposals/auth.md (accepted 2026-12-22 with its recommendations) and
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md.
Update docs/SPEC.md for what this task builds (the sections in `spec:`), marking every choice the spec
and the proposal leave open as an assumption (`discipline assumptions add`). docs/ is not in `owns`
(as for managed-postgres/01: `main`'s work file owns it); this branch lives in the fork, so change it
anyway and say so under "Built".

Done: the tests below pass, and the gate.

## Tests

- `server/internal/oidc/mode_test.go` (real Postgres; Keycloak for the owner's link): owner only;
  `owner_not_linked`; switching ends other password sessions; each password route refused in `oidc`
  mode and working again after switching back; a password reset link of another workspace still works.
- `server/cmd/crmd/admin_test.go`: `sign-in-mode` both ways, unknown slug, the event's actor.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->
