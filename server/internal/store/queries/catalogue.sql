-- Products, pipelines, stages and lost reasons (docs/SPEC.md §3.2, §3.6): package
-- server/internal/pipeline.

-- name: CreateProduct :one
INSERT INTO products (workspace_id, id, business_line_id, name)
VALUES (@workspace_id, @id, @business_line_id, @name)
RETURNING *;

-- name: LockProduct :one
SELECT * FROM products
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: RenameProduct :one
UPDATE products SET name = @name, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ArchiveProduct :one
UPDATE products SET archived_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListProducts :many
-- The products of the lines the reader may see (of one line, when business_line_id is given), by line
-- and name; archived ones only when asked for.
SELECT * FROM products
WHERE workspace_id = @workspace_id AND (@all_lines::boolean OR business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR business_line_id = sqlc.narg(business_line_id))
  AND (@include_archived::boolean OR archived_at IS NULL)
ORDER BY business_line_id, lower(name), id;

-- name: CreatePipeline :one
-- A pipeline at the end of its line's pipelines. The caller holds the line's lock (LockBusinessLine),
-- so two pipelines created at once never take the same position.
INSERT INTO pipelines (workspace_id, id, business_line_id, name, motion_type, position)
SELECT @workspace_id, @id, @business_line_id, @name, @motion_type, coalesce(max(position), 0) + 1
FROM pipelines WHERE workspace_id = @workspace_id AND business_line_id = @business_line_id
RETURNING *;

-- name: LockPipeline :one
-- The pipeline, locked until the transaction ends: a command that changes it or its stages reads it here.
SELECT * FROM pipelines
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: RenamePipeline :one
UPDATE pipelines SET name = @name, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ArchivePipeline :one
UPDATE pipelines SET archived_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: TouchPipeline :one
-- A new version of the pipeline: its stages were added, removed or reordered.
UPDATE pipelines SET version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListPipelines :many
-- The pipelines of the lines the reader may see (of one line, when business_line_id is given), by line
-- and position; archived ones only when asked for.
SELECT * FROM pipelines
WHERE workspace_id = @workspace_id AND (@all_lines::boolean OR business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR business_line_id = sqlc.narg(business_line_id))
  AND (@include_archived::boolean OR archived_at IS NULL)
ORDER BY business_line_id, position, id;

-- name: CreateStage :one
-- A stage at the end of its pipeline. The caller holds the pipeline's lock (LockPipeline).
INSERT INTO stages (workspace_id, id, pipeline_id, name, position, win_probability, rotting_days)
SELECT @workspace_id, @id, @pipeline_id, @name, coalesce(max(position), 0) + 1, @win_probability, sqlc.narg(rotting_days)
FROM stages WHERE workspace_id = @workspace_id AND pipeline_id = @pipeline_id
RETURNING *;

-- name: GetStagePipeline :one
-- The pipeline of the stage (a stage never moves to another pipeline): commands lock the pipeline
-- before its stages, so they never wait for each other in opposite orders.
SELECT pipeline_id FROM stages
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockStage :one
SELECT * FROM stages
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateStage :one
UPDATE stages SET name = @name, win_probability = @win_probability, rotting_days = sqlc.narg(rotting_days), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: DeleteStage :exec
-- Deletes the stage and closes the gap it leaves in its pipeline's positions.
WITH gone AS (
    DELETE FROM stages WHERE stages.workspace_id = @workspace_id AND stages.id = @id
    RETURNING stages.pipeline_id, stages.position
)
UPDATE stages s SET position = s.position - 1
FROM gone
WHERE s.workspace_id = @workspace_id AND s.pipeline_id = gone.pipeline_id AND s.position > gone.position;

-- name: ListStages :many
-- The stages of the pipelines, by pipeline and position.
SELECT * FROM stages
WHERE workspace_id = @workspace_id AND pipeline_id = ANY (@pipeline_ids::uuid[])
ORDER BY pipeline_id, position;

-- name: ReorderStages :exec
-- Puts the pipeline's stages in the order of ids, which names each of them once.
UPDATE stages s SET position = o.ord
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
WHERE s.workspace_id = @workspace_id AND s.pipeline_id = @pipeline_id AND s.id = o.id;

-- name: LockLostReasons :exec
-- Serialises the commands that add, archive or reorder the workspace's lost reasons, until the
-- transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('lost_reasons:' || sqlc.arg(workspace_id)::uuid::text, 0));

-- name: CreateLostReason :one
-- A lost reason at the end of the list. The caller holds LockLostReasons.
INSERT INTO lost_reasons (workspace_id, id, label, position)
SELECT @workspace_id, @id, @label, coalesce(max(position), 0) + 1
FROM lost_reasons WHERE workspace_id = @workspace_id
RETURNING *;

-- name: CountLostReasons :one
-- How many lost reasons the workspace has, archived ones included.
SELECT count(*) FROM lost_reasons WHERE workspace_id = @workspace_id;

-- name: LockLostReason :one
SELECT * FROM lost_reasons
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: RelabelLostReason :one
UPDATE lost_reasons SET label = @label, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ArchiveLostReason :one
UPDATE lost_reasons SET archived_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListLostReasons :many
-- The workspace's lost reasons in order; archived ones only when asked for.
SELECT * FROM lost_reasons
WHERE workspace_id = @workspace_id AND (@include_archived::boolean OR archived_at IS NULL)
ORDER BY position;

-- name: ReorderLostReasons :exec
-- Puts the reasons in use first, in the order of ids, and the archived ones after them in the order
-- they had, whatever ids says of them.
WITH wanted AS (
    SELECT o.id, o.ord FROM unnest(@ids::uuid[]) WITH ORDINALITY AS o (id, ord)
), ranked AS (
    SELECT r.id, row_number() OVER (ORDER BY r.archived_at IS NOT NULL, w.ord NULLS LAST, r.position) AS pos
    FROM lost_reasons r LEFT JOIN wanted w ON w.id = r.id
    WHERE r.workspace_id = @workspace_id
)
UPDATE lost_reasons r SET position = ranked.pos
FROM ranked
WHERE r.workspace_id = @workspace_id AND r.id = ranked.id;
