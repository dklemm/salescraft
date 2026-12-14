-- Custom field definitions (docs/SPEC.md §3.8): package server/internal/customfield.

-- name: LockCustomFields :exec
-- Serialises the commands that add or reorder the custom fields of one entity type, until the
-- transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('custom_fields:' || sqlc.arg(workspace_id)::uuid::text || ':' || sqlc.arg(entity_type)::text, 0));

-- name: CreateCustomField :one
-- A field at the end of its entity type's fields in its scope (the workspace, or one line). The caller
-- holds LockCustomFields for the entity type.
INSERT INTO custom_field_defs (workspace_id, id, entity_type, business_line_id, key, label, type, options, required, position)
SELECT @workspace_id, @id, @entity_type, sqlc.narg(business_line_id), @key, @label, @type, @options, @required, coalesce(max(position), 0) + 1
FROM custom_field_defs
WHERE workspace_id = @workspace_id AND entity_type = @entity_type
  AND business_line_id IS NOT DISTINCT FROM sqlc.narg(business_line_id)::uuid
RETURNING *;

-- name: GetCustomField :one
-- The field, unlocked: what a command reads to learn which locks to take before LockCustomField.
SELECT * FROM custom_field_defs
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockCustomField :one
-- Commands lock in one order, so none deadlocks another: the field's business line, then LockCustomFields for
-- the entity type, then the field rows; a reorder's UPDATE row-locks every field of its scope.
SELECT * FROM custom_field_defs
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateCustomField :one
UPDATE custom_field_defs SET label = @label, options = @options, required = @required, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ArchiveCustomField :one
UPDATE custom_field_defs SET archived_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListCustomFields :many
-- The fields of the lines the reader may see, and the workspace-wide ones: of one entity type when
-- entity_type is given; when business_line_id is given, the fields that apply to a record of that
-- line (the workspace-wide ones and the line's). By entity type, workspace-wide before the lines',
-- and position; archived ones only when asked for.
SELECT * FROM custom_field_defs
WHERE workspace_id = @workspace_id
  AND (business_line_id IS NULL OR @all_lines::boolean OR business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(entity_type)::text IS NULL OR entity_type = sqlc.narg(entity_type))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR business_line_id IS NULL OR business_line_id = sqlc.narg(business_line_id))
  AND (@include_archived::boolean OR archived_at IS NULL)
ORDER BY entity_type, business_line_id NULLS FIRST, position, id;

-- name: ListCustomFieldDefs :many
-- Every field of the entity type, archived ones included: what the validator checks a record's
-- values against.
SELECT * FROM custom_field_defs
WHERE workspace_id = @workspace_id AND entity_type = @entity_type
ORDER BY business_line_id NULLS FIRST, position, id;

-- name: ListCustomFieldsInScope :many
-- The fields in use of the entity type in one scope (the workspace when business_line_id is NULL), in
-- order.
SELECT * FROM custom_field_defs
WHERE workspace_id = @workspace_id AND entity_type = @entity_type
  AND business_line_id IS NOT DISTINCT FROM sqlc.narg(business_line_id)::uuid
  AND archived_at IS NULL
ORDER BY position;

-- name: ReorderCustomFields :exec
-- Puts the scope's fields in use first, in the order of ids, and the archived ones after them in the
-- order they had, whatever ids says of them.
WITH wanted AS (
    SELECT o.id, o.ord FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
), ranked AS (
    SELECT f.id, row_number() OVER (ORDER BY f.archived_at IS NOT NULL, w.ord NULLS LAST, f.position) AS pos
    FROM custom_field_defs f LEFT JOIN wanted w ON w.id = f.id
    WHERE f.workspace_id = @workspace_id AND f.entity_type = @entity_type
      AND f.business_line_id IS NOT DISTINCT FROM sqlc.narg(business_line_id)::uuid
)
UPDATE custom_field_defs f SET position = ranked.pos
FROM ranked
WHERE f.workspace_id = @workspace_id AND f.id = ranked.id;
