---
title: 'Workspace commands: crmd-only operator permission, per-workspace lock for membership changes, actor read from the membership per request'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [tenancy, architecture] # one or two of the spec's areas, e.g. invoicing
spec: ["2", "3.1", "3.12"]   # the docs/SPEC.md section(s)
tests: [server/internal/workspace/workspace_test.go, server/internal/workspace/access_test.go, server/cmd/crmd/admin_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/04          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/04 (workspaces, users, memberships, roles and business-line access): the brief asks for
`crmd admin create-workspace` to run as actor `system` with an event, for "a workspace always keeps at
least one owner", and for the role table to live in one place used by the authorisation chain.

## Decision

- **Operator commands** are ordinary commands (`workspace.create`, defined by
  `workspace.CreateCommand(links)`) run through the command layer as the system actor, so they get the
  one transaction and the one event like every other change. They require a new permission,
  `command.PermOperator`, which no role and no agent holds, only crmd itself; they are kept out of
  `app.Commands()`, so no adapter exposes them and they are not in `api/openapi.yaml`. crmd builds a
  layer of its own with just that command (`workspace.Create`). The system actor's `Workspace` is the
  new workspace's id, so the workspace row passes row-level security in the same transaction.
- **The set-password link** goes through the `workspace.SetPasswordLinks` interface, called inside the
  creating transaction (it gets the `command.Tx`), so a stored token exists only for a workspace that
  does; the output's `EventResult` drops the link from the event and the idempotency key. Until task 05
  implements it, crmd uses `NoSetPasswordLinks` and says no link was issued.
- **Membership changes are serialised per workspace** by a transaction-scoped advisory lock
  (`LockMemberships`: `pg_advisory_xact_lock` on `memberships:<workspace id>`), taken before the target
  membership is read. The last-owner check then counts owners; two owners demoting each other at once
  leave one (tested).
- **The role table stays in `server/internal/command/permission.go`** (`rolePermissions`, read through
  `command.Allowed`); handlers here only add the rules the table cannot express (the owner role, the
  last owner, access fixed for owners and admins).
- **Actors are read from the membership per request** (`workspace.ActorFor`): role and line access as
  stored now, so a change of role or access applies from the next request. `Actor.HasAllLines` is the
  one place that says owners, admins and crmd see every line.
- **Line scoping for reads and writes:** queries of line-scoped records filter in SQL with
  `workspace.ScopeOf(actor)` (`WHERE (@all_lines OR business_line_id = ANY (@lines))`); commands that
  name a record by id check its line with `workspace.Visible`, which answers the command's own not-found
  error; commands that name a line in their input are refused by the layer's `BusinessLineAccess` check.
- **Database backing for the rules:** `memberships_owners_and_admins_have_all_lines` (CHECK), composite
  `(workspace_id, …)` foreign keys from `membership_lines`, emails lower-cased by Postgres (`lower()` in
  the queries, CHECK on the column) so Go and the database never disagree about case.

## Alternatives turned down

- **`workspace.create` in the public registry, refused by permission:** it would appear in the OpenAPI
  document and invite a public signup route that Q1 of the foundation answers ruled out.
- **Writing the workspace, user and membership in crmd directly (no command):** breaks "every change is
  a command" and leaves no event.
- **`SELECT … FOR UPDATE` on the owner memberships after locking the target:** two owners demoting each
  other lock in opposite orders and deadlock (a 500 for one of them).
- **Locking the workspace row (`FOR UPDATE`) as the mutex:** it conflicts with the `FOR KEY SHARE`
  every foreign-key check on `workspace_id` takes, so it would stall every other command's event insert
  in the workspace while held.
- **Keeping the role and lines in the session:** a demoted admin would keep admin rights until the
  session ends.
- **Lower-casing emails in Go:** Go's and Postgres's case mappings differ outside ASCII; a mismatch
  would hit the CHECK as a 500.

## Conventions taken during the build

- Membership commands take the membership id (`membershipId`), not the user id: the membership is the
  record with the version.
- `membership.change_role` to the role a membership has already changes nothing (no new version) and
  still writes its event.
- `membership.change_access` sorts and de-duplicates the chosen lines; up to 100.
- Business line and workspace names are trimmed and at most 100 characters; user names at most 200.
- `crmd admin create-workspace` needs only `CRM_DATABASE_URL` (it does not migrate); flags missing or
  unknown exit 2, a refusal exits 1 with the command's code and detail.
