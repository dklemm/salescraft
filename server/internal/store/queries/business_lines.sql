-- Business lines (docs/SPEC.md §3.2): a name, a colour, a default currency; archived lines stay for
-- the records in them.

-- name: CreateBusinessLine :one
INSERT INTO business_lines (workspace_id, id, name, colour, default_currency)
VALUES (@workspace_id, @id, @name, @colour, @default_currency)
RETURNING *;

-- name: LockBusinessLine :one
-- The business line, locked until the transaction ends: a command that changes the line, or adds a
-- pipeline to it, reads it here. FOR NO KEY UPDATE, so other commands' foreign-key checks on the line
-- go on while it is held.
SELECT * FROM business_lines
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateBusinessLine :one
UPDATE business_lines SET name = @name, colour = @colour, default_currency = @default_currency, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetBusinessLineArchived :one
-- Archives the line (now) or restores it.
UPDATE business_lines SET archived_at = CASE WHEN @archived::boolean THEN now() END, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListBusinessLines :many
-- The workspace's business lines the reader may see: all of them, or only those in lines; archived
-- ones only when asked for.
SELECT * FROM business_lines
WHERE workspace_id = @workspace_id AND (@all_lines::boolean OR id = ANY (@lines::uuid[]))
  AND (@include_archived::boolean OR archived_at IS NULL)
ORDER BY lower(name), id;

-- name: ListBusinessLineColours :many
-- The colours of the workspace's lines that are not archived, for the colour a new line gets by default.
SELECT colour FROM business_lines
WHERE workspace_id = @workspace_id AND archived_at IS NULL;

-- name: CountBusinessLines :one
-- How many of ids are business lines of the workspace.
SELECT count(*) FROM business_lines
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);
