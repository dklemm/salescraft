-- Sign-in (docs/SPEC.md §4.5): the workspace directory, sessions, invites and password links. The auth
-- package calls these, except DeleteMemberSessions, which the workspace package calls when a
-- membership is removed (membership.remove, R-4.5.5).

-- name: GetWorkspaceIDBySlug :one
-- The workspace directory: readable without a workspace (a global table).
SELECT workspace_id FROM workspace_slugs
WHERE slug = @slug;

-- name: InsertSession :exec
-- absolute_expires_at is set for a provider's session only (method oidc): its fixed end.
INSERT INTO sessions (id, token_hash, user_id, workspace_id, created_at, last_seen, expires_at, method, absolute_expires_at)
VALUES (@id, @token_hash, @user_id, @workspace_id, @now, @now, @expires_at, @method, sqlc.narg(absolute_expires_at));

-- name: GetSession :one
-- The live session of this token in this workspace: a session of another workspace is not found, nor
-- one past its sliding expiry. That covers a provider's fixed end too: sessions_absolute_end keeps
-- expires_at at or before absolute_expires_at.
SELECT * FROM sessions
WHERE token_hash = @token_hash AND workspace_id = @workspace_id AND expires_at > @now;

-- name: TouchSession :execrows
-- Slides the session's expiry to the one the caller worked out (never past the fixed end). No row: the
-- session ended meanwhile.
UPDATE sessions SET last_seen = @now, expires_at = @expires_at
WHERE id = @id;

-- name: DeleteSession :execrows
DELETE FROM sessions
WHERE id = @id;

-- name: DeleteUserSessions :execrows
-- Every session of the user, in every workspace (a password reset).
DELETE FROM sessions
WHERE user_id = @user_id;

-- name: DeleteMemberSessions :execrows
-- Every session of the user in one workspace (their membership is removed).
DELETE FROM sessions
WHERE user_id = @user_id AND workspace_id = @workspace_id;

-- name: DeleteWorkspacePasswordSessions :execrows
-- Every password session of the workspace but those of the user who keeps theirs (the owner switching
-- it to oidc; uuid.Nil keeps none): workspace.set_sign_in_mode, docs/SPEC.md R-4.5.31.
DELETE FROM sessions
WHERE workspace_id = @workspace_id AND method = 'password' AND user_id <> @keep_user_id;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions
WHERE user_id = @user_id AND expires_at <= @now;

-- name: InsertInvite :one
INSERT INTO invites (workspace_id, id, email, role, all_lines, token_hash, invited_by, created_at, expires_at)
VALUES (@workspace_id, @id, lower(@email), @role, @all_lines, @token_hash, @invited_by, @created_at, @expires_at)
RETURNING *;

-- name: InsertInviteLines :exec
INSERT INTO invite_lines (workspace_id, invite_id, business_line_id)
SELECT @workspace_id, @invite_id, unnest(@lines::uuid[]);

-- name: ListInviteLines :many
SELECT business_line_id FROM invite_lines
WHERE workspace_id = @workspace_id AND invite_id = @invite_id
ORDER BY business_line_id;

-- name: GetInviteByToken :one
SELECT * FROM invites
WHERE workspace_id = @workspace_id AND token_hash = @token_hash;

-- name: LockInvite :one
-- The invite, locked until the transaction ends: accepting and revoking read its state here.
SELECT * FROM invites
WHERE workspace_id = @workspace_id AND id = @id
FOR UPDATE;

-- name: AcceptInvite :exec
UPDATE invites SET accepted_at = @now, accepted_by = @user_id
WHERE workspace_id = @workspace_id AND id = @id;

-- name: RevokeInvite :exec
UPDATE invites SET revoked_at = @now
WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetOpenInviteByEmail :one
-- The newest invite for this email that can still be accepted: what membership.join gives someone who
-- joins on their first sign-in with the workspace's provider.
SELECT * FROM invites
WHERE workspace_id = @workspace_id AND email = lower(@email)
  AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > @now
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: IsMemberByEmail :one
-- Whether the user with this email is a member of the workspace already.
SELECT EXISTS (
    SELECT FROM memberships JOIN users ON users.id = memberships.user_id
    WHERE memberships.workspace_id = @workspace_id AND users.email = lower(@email)
);

-- name: InsertPasswordToken :exec
-- The link records the user's password version now: it dies when the password changes.
INSERT INTO password_tokens (workspace_id, id, user_id, purpose, token_hash, created_at, expires_at, password_version)
SELECT @workspace_id, @id, @user_id, @purpose, @token_hash, @created_at, @expires_at, users.password_version
FROM users WHERE users.id = @user_id;

-- name: GetPasswordTokenByToken :one
SELECT * FROM password_tokens
WHERE workspace_id = @workspace_id AND token_hash = @token_hash;

-- name: LockPasswordToken :one
SELECT * FROM password_tokens
WHERE workspace_id = @workspace_id AND id = @id
FOR UPDATE;

-- name: UsePasswordToken :exec
UPDATE password_tokens SET used_at = @now
WHERE workspace_id = @workspace_id AND id = @id;

-- name: ListOpenInvites :many
-- The workspace's invites that were neither accepted nor revoked, expired ones included (they can
-- still be revoked), newest first.
SELECT * FROM invites
WHERE workspace_id = @workspace_id AND accepted_at IS NULL AND revoked_at IS NULL
ORDER BY created_at DESC, id DESC;

-- name: ListLinesOfInvites :many
-- The chosen lines of the given invites (those ListOpenInvites returned). By id, not by the open state
-- again: an invite revoked or accepted between the two statements (each sees its own snapshot) still
-- finds its lines, so no invite is listed with chosen access and no lines.
SELECT invite_id, business_line_id FROM invite_lines
WHERE workspace_id = @workspace_id AND invite_id = ANY (@invite_ids::uuid[])
ORDER BY invite_id, business_line_id;
