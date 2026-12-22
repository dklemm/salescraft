---
title: 'Blocking removed members in oidc mode, letting them back in, invites as advance settings'
proposal: docs/proposals/auth.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/internal/oidc/, server/internal/auth/, server/internal/workspace/, server/internal/i18n/, server/internal/httpapi/, server/internal/app/, server/migrations/, server/internal/store/, api/, web/src/api/generated/, server/cmd/crmd/main.go, server/internal/mcp/catalogue.go, server/internal/command/policy.go, server/internal/testutil/] # the paths this task changes; nobody else edits them meanwhile
depends-on: [auth/03]        # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
alone: yes                   # yes: committed in a batch of its own (migrations, shared configuration, the gate)
spec: [docs/SPEC.md §2, docs/SPEC.md §4.5] # the docs/SPEC.md section(s)
acceptance: [server/internal/oidc/block_test.go, server/internal/workspace/block_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-22T13:51:52.314Z'
base: 76425129979c9cbdd45e3ccd226b05de42d1b09c
built: '2026-12-22T14:27:35.129Z'
built-tree: 5478b34d191d2075b9395c0c0e2f1b718c4feda3
units: [api-contract, cli, server-agents, server-auth, server-core, server-crm, server-inbound, server-store, web, web-agents, web-crm, web-inbound, web-reports, web-ui]
blocked-by:
---

## Brief

Build step 4 of docs/proposals/auth.md (§3.1 `blocked_members`, §3.2 `membership.remove`,
`membership.unblock`, invites in `oidc` mode).

- **Migration.** `blocked_members`, a tenant table (RLS ENABLE + FORCE): `user_id`, `blocked_by`,
  `blocked_at`, optional `reason`; primary key (`workspace_id`, `user_id`).
- **`membership.remove`** in `oidc` mode also inserts the block, in its transaction (R-2.4, R-4.5.5).
  In `password` mode it is unchanged.
- **`membership.unblock`** (permission `members`; `404 member_not_blocked`). The person rejoins on their
  next sign-in as a newcomer.
- **The decision** (task 02's function) now refuses a blocked person: `oidc_blocked`.
- **Invites in `oidc` mode:** `invite.create` deletes a block for that email's user; the email (all 12
  locales, `server/internal/i18n`, written for each market) says "sign in with <name> at <workspace
  URL>" and carries no token; `membership.join` uses the invite (task 02).
- **Query** `GET /v1/members/blocked` (owners and admins): `{blocked: [{user, blockedBy, blockedAt,
  reason}]}`.
- Run `make gen`.

Rests on docs/proposals/auth.md (accepted 2026-12-22 with its recommendations) and
docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md.
Update docs/SPEC.md for what this task builds (the sections in `spec:`), marking every choice the spec
and the proposal leave open as an assumption (`discipline assumptions add`). docs/ is not in `owns`
(as for managed-postgres/01: `main`'s work file owns it); this branch lives in the fork, so change it
anyway and say so under "Built".

Done: the tests below pass, and the gate.

## Tests

- `server/internal/workspace/block_test.go` (real Postgres): remove blocks in `oidc` mode only;
  unblock; permission; cross-tenant isolation test for `blocked_members`; a user blocked in A can
  still join B.
- `server/internal/oidc/block_test.go` (Keycloak): a removed member is refused `oidc_blocked`; after
  unblock, or a new invite, they rejoin with the newcomer access, or the invite's.
- i18n catalogue tests cover the new email in every locale.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Migration 00033 `blocked_members` (tenant table, RLS ENABLE + FORCE, fixture in the store's
  cross-tenant test). `membership.remove` takes an optional `reason`, blocks in `oidc` mode and answers
  `blocked`; `membership.unblock`; `GET /v1/members/blocked` (`blocked_members.list`, policy category
  read); the decision reads the block (`oidc_blocked`); `invite.create` lifts the invitee's block and
  in `oidc` mode sends `invite.body.oidc` (12 locales) without a token. `make gen` run.
- Convention: a member is never blocked: `workspace.Join` lifts the block; `membership.remove` reads
  the mode share-locked before the membership lock
  (docs/decisions/2026-12-22-a-member-is-never-blocked-every-join-lifts-the-block-and-mem.md).
- Assumptions (to list in docs/assumptions/auth.md as A26 to A31; the spec marks them): A26 the
  removal's optional reason; A27 an invite lifts the block in either mode and any join lifts it; A28
  revoking that invite does not block again; A29 the oidc invite email's content and link; A30 the
  blocked list's order and absent fields; A31 a person let back in who never linked an identity needs
  an invite to rejoin (A19's rule).
- docs/ is not in `owns`: the spec (§2, R-2.4, R-4.5.6 intro, R-4.5.10, R-4.5.27, R-4.5.28, new
  R-4.5.34 and R-4.5.35), this file and the decision were changed anyway, as the brief says.
