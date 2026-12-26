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

-- name: BlockMember :exec
-- Blocks the user in the workspace (membership.remove in oidc mode, docs/SPEC.md R-4.5.34); blocking
-- them again records the latest removal.
INSERT INTO blocked_members (workspace_id, user_id, blocked_by, blocked_at, reason)
VALUES (@workspace_id, @user_id, sqlc.narg(blocked_by), @blocked_at, sqlc.narg(reason))
ON CONFLICT (workspace_id, user_id) DO UPDATE
SET blocked_by = excluded.blocked_by, blocked_at = excluded.blocked_at, reason = excluded.reason;

-- name: UnblockMember :one
-- Lets the user back in: the block as it was, no row when they were not blocked.
DELETE FROM blocked_members
WHERE workspace_id = @workspace_id AND user_id = @user_id
RETURNING *;

-- name: UnblockMemberByEmail :many
-- Lets the user with the email back in (invite.create), whether or not they were blocked, and answers
-- the user it let back in (none when they were not blocked).
DELETE FROM blocked_members b
USING users u
WHERE b.workspace_id = @workspace_id AND b.user_id = u.id AND u.email = lower(@email)
RETURNING b.user_id;

-- name: IsBlocked :one
SELECT EXISTS (
    SELECT 1 FROM blocked_members
    WHERE workspace_id = @workspace_id AND user_id = @user_id
);

-- name: ListBlockedMembers :many
-- The workspace's blocked people with their users and who blocked them, the latest block first.
SELECT b.user_id, u.email, u.name, b.blocked_by, by_user.email AS blocked_by_email, by_user.name AS blocked_by_name,
       b.blocked_at, b.reason
FROM blocked_members b
JOIN users u ON u.id = b.user_id
LEFT JOIN users by_user ON by_user.id = b.blocked_by
WHERE b.workspace_id = @workspace_id
ORDER BY b.blocked_at DESC, b.user_id;
