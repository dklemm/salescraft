---
title: 'Workspaces, users, memberships, roles and business-line access'
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [server/, api/]        # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/03]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [2, 3.1]               # the docs/SPEC.md section(s)
acceptance: [server/internal/workspace/workspace_test.go, server/internal/workspace/access_test.go, server/cmd/crmd/admin_test.go] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T16:09:45.540Z'
base: cf400a02bbcab3cc44395dc248f4aa39d3747ebe
built: '2026-12-14T16:27:04.613Z'
built-tree: 3bd3bf7e6f0904d25e3f03ead25b274b32a7162b
units: [api-contract, server-core, server-tenancy-auth]
blocked-by:
---

## Brief

Step 4 of the foundation proposal: workspaces, users, memberships, roles and business-line access
(spec §2, §3.1; docs/decisions/2026-12-14-foundation-answers-workspace-creation-email-routing-mfa-line.md).

- Migrations: `users` (global: id, email unique lower-cased, name, password_hash nullable, locale,
  created_at); `business_lines` (minimal: workspace_id, id, name, version); `memberships` (workspace_id,
  user_id, role `owner|admin|member`, `all_lines` boolean, version); `membership_lines` (workspace_id,
  membership_id, business_line_id). Register fixtures for the isolation-test generator.
- Package `server/internal/workspace` with commands `workspace.rename`, `business_line.create` (minimal:
  name), `membership.change_role`, `membership.change_access` (all lines, or a set of one or more lines),
  `membership.remove`; queries: current workspace, members with role and access, business lines.
- Rules: owners and admins always have all lines (`all_lines` forced true); a workspace always keeps at
  least one owner; only owners grant or remove the owner role; admins manage members per the spec §2
  table; "all lines" is a flag, so it includes lines created later.
- The role → permission table from spec §2 lives in one place, used by the authorisation chain.
- `crmd admin create-workspace --slug <s> --name <n> --owner-email <e>`: creates the workspace, the user
  (if new) and the owner membership in one transaction (actor `system`, with an event), and prints a
  one-time set-password link through an interface that task 05 implements.
- Add rule IDs (R-2.n) to docs/SPEC.md §2/§3.1 for what this task builds, each named by a test.

Read first: CLAUDE.md (rules), docs/SPEC.md §4 (architecture), docs/proposals/foundation.md (§3 design,
§5 tests), .agents/review-context.md ("architecture", "tests"). Tool versions from mise.toml. Docker is the
host's rootless daemon (see .agents/ENVIRONMENT.md): if test containers' ports are unreachable from the
sandbox, record it in ENVIRONMENT.md "Gotchas" and add a `make test-server-docker` runner as described
in /discipline:stack's go-react-postgres example. Check every new dependency (maintained, licence not
AGPL/SSPL/BUSL) and pin it. Keep `make check` green; never weaken lint.

## Tests

- `workspace_test.go`: each command's happy path and its denials per role; last-owner protection.
- `access_test.go`: property test (rapid): random members with random line sets and random records
  tagged with lines → a restricted member never sees or changes a record of another line; `all_lines`
  members see lines created after they joined.
- `admin_test.go`: create-workspace creates workspace, user, owner membership and one event; a second
  run with the same slug fails cleanly.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

Conventions taken without asking (technical, recorded in
docs/decisions/2026-12-14-workspace-commands-crmd-only-operator-permission-per-workspa.md):

- Migration 3 (`00003_members.sql`): `workspaces.version`; `users` (global, declared in the isolation
  test's `globalTables`); `business_lines`, `memberships`, `membership_lines` as standard tenant tables
  with composite foreign keys and isolation fixtures. A CHECK keeps owners and admins on all lines.
- `server/internal/workspace`: commands `workspace.rename` (settings), `business_line.create`
  (settings), `membership.change_role`, `membership.change_access`, `membership.remove` (members), all
  in `app.Commands()` and `api/openapi.yaml`; queries in `workspace.Reader` (`Current`, `Members`,
  `BusinessLines`); `workspace.ActorFor` builds a user's actor from their membership (for task 05);
  `workspace.ScopeOf` and `workspace.Visible` for line-scoped reads and writes.
- `crmd admin create-workspace` runs the operator command `workspace.create` (permission
  `command.PermOperator`, held only by crmd, not exposed) through the command layer as actor `system`.
  The set-password link goes through `workspace.SetPasswordLinks` (called in the creating transaction;
  the event keeps the output without the link); crmd uses `NoSetPasswordLinks` until task 05.
- Membership changes take a per-workspace advisory lock, so the last-owner rule holds under
  concurrency without deadlocks.
- `command.Actor.HasAllLines` added; `config.LoadDatabaseURL` added for the admin command.
- Spec rules R-2.1–R-2.6 and R-3.1.1, each named by a test; §3.12, §4.4, §4.6 and §5.3 updated.

Assumptions (reported to the workflow for docs/assumptions/foundation.md; the spec marks them #a19–#a25
in the order reported):

- A19: business line names are unique per workspace, case-insensitively (409 `business_line_name_taken`).
- A20: removing a membership deletes it (no soft-delete); the event records it; the user stays.
- A21: every member and agent of a workspace may read its member list (emails, roles, access).
- A22: a member made from an owner or admin keeps all lines until their access is changed.
- A23: a record in a line the actor has no access to answers as not found (404), not 403.
- A24: the queries are a Go query layer for now; their REST `GET` routes come with sign-in (05/06).
- A25: `create-workspace` takes an optional `--owner-name`; an existing user keeps their name and gets
  no link when they already have a password.
