-- name: CreateWorkspace :one
INSERT INTO workspaces (id, slug, name, default_locale)
VALUES (@id, @slug, @name, @default_locale)
RETURNING *;

-- name: GetWorkspace :one
SELECT * FROM workspaces
WHERE id = @id;
