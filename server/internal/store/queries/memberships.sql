-- Memberships and their access per business line (docs/SPEC.md §2).

-- name: CreateMembership :one
INSERT INTO memberships (workspace_id, id, user_id, role, all_lines)
VALUES (@workspace_id, @id, @user_id, @role, @all_lines)
RETURNING *;

-- name: LockMembership :one
-- The membership, locked until the transaction ends: a command that changes it reads its version here.
SELECT * FROM memberships
WHERE workspace_id = @workspace_id AND id = @id
FOR UPDATE;

-- name: LockMemberships :exec
-- Serialises the commands that change the workspace's memberships, until the transaction ends: two
-- commands that each take the owner role from someone cannot both still see the other's owner and
-- leave none. (A lock per workspace, taken first, so they cannot deadlock either.)
SELECT pg_advisory_xact_lock(hashtextextended('memberships:' || sqlc.arg(workspace_id)::uuid::text, 0));

-- name: CountOwners :one
SELECT count(*) FROM memberships
WHERE workspace_id = @workspace_id AND role = 'owner';

-- name: UpdateMembership :one
UPDATE memberships SET role = @role, all_lines = @all_lines, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: DeleteMembership :exec
DELETE FROM memberships
WHERE workspace_id = @workspace_id AND id = @id;

-- name: DeleteMembershipLines :exec
DELETE FROM membership_lines
WHERE workspace_id = @workspace_id AND membership_id = @membership_id;

-- name: InsertMembershipLines :exec
INSERT INTO membership_lines (workspace_id, membership_id, business_line_id)
SELECT @workspace_id, @membership_id, unnest(@lines::uuid[]);

-- name: GetMembershipByUser :one
SELECT * FROM memberships
WHERE workspace_id = @workspace_id AND user_id = @user_id;

-- name: ListMembers :many
-- The workspace's memberships with their users, oldest first.
SELECT sqlc.embed(memberships), users.email, users.name
FROM memberships JOIN users ON users.id = memberships.user_id
WHERE memberships.workspace_id = @workspace_id
ORDER BY memberships.created_at, memberships.id;

-- name: ListMembershipLines :many
-- The chosen lines of the workspace's memberships (of one, when membership_id is given).
SELECT membership_id, business_line_id FROM membership_lines
WHERE workspace_id = @workspace_id AND (sqlc.narg(membership_id)::uuid IS NULL OR membership_id = sqlc.narg(membership_id))
ORDER BY membership_id, business_line_id;
