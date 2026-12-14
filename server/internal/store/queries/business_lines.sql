-- Business lines (docs/SPEC.md §3.2), minimal for now: a name.

-- name: CreateBusinessLine :one
INSERT INTO business_lines (workspace_id, id, name)
VALUES (@workspace_id, @id, @name)
RETURNING *;

-- name: ListBusinessLines :many
-- The workspace's business lines the reader may see: all of them, or only those in lines.
SELECT * FROM business_lines
WHERE workspace_id = @workspace_id AND (@all_lines::boolean OR id = ANY (@lines::uuid[]))
ORDER BY lower(name), id;

-- name: CountBusinessLines :one
-- How many of ids are business lines of the workspace.
SELECT count(*) FROM business_lines
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);
