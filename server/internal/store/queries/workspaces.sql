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
