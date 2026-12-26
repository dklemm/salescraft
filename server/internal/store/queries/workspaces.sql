-- name: CreateWorkspace :one
INSERT INTO workspaces (id, slug, name, default_locale)
VALUES (@id, @slug, @name, @default_locale)
RETURNING *;

-- name: GetWorkspace :one
SELECT * FROM workspaces
WHERE id = @id;

-- name: LockWorkspace :one
-- The workspace, locked until the transaction ends: a command that changes it reads its version here.
-- FOR NO KEY UPDATE, not FOR UPDATE: it changes no key, so other commands' foreign-key checks on
-- workspace_id (FOR KEY SHARE) go on while it is held.
SELECT * FROM workspaces
WHERE id = @id
FOR NO KEY UPDATE;

-- name: RenameWorkspace :one
UPDATE workspaces SET name = @name, version = version + 1
WHERE id = @id
RETURNING *;

-- name: SetWorkspaceSignInMode :one
-- workspace.set_sign_in_mode (docs/SPEC.md R-4.5.31), after LockWorkspace.
UPDATE workspaces SET sign_in_mode = @sign_in_mode, version = version + 1
WHERE id = @id
RETURNING *;

-- name: ShareWorkspaceSignInMode :one
-- The workspace's sign-in mode, share-locked until the transaction ends: a command that signs in or sets
-- a password with one reads it here, so a switch to oidc (LockWorkspace, FOR NO KEY UPDATE) waits for
-- it to commit, and then ends the session it made, or it waits for the switch and sees oidc.
SELECT sign_in_mode FROM workspaces
WHERE id = @id
FOR SHARE;
