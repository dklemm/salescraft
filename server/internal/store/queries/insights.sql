-- Insights (docs/SPEC.md §3.13 R-3.13.8): package server/internal/insight writes, decides and reads
-- them; accepting one inserts its suggestions' proposals (InsertProposal with insight_id).

-- name: InsightScopeLine :one
-- The scope's record in use, and its business line (NULL for a person, an organisation or the
-- workspace, which belong to none): no row when the record does not exist or is deleted.
SELECT s.line::uuid AS line
FROM (
    SELECT NULL::uuid AS line WHERE @scope_type::text = 'workspace'
    UNION ALL
    SELECT b.id FROM business_lines b WHERE @scope_type::text = 'business_line' AND b.workspace_id = @workspace_id::uuid AND b.id = @scope_id::uuid
    UNION ALL
    SELECT p.business_line_id FROM pipelines p WHERE @scope_type::text = 'pipeline' AND p.workspace_id = @workspace_id::uuid AND p.id = @scope_id::uuid
    UNION ALL
    SELECT d.business_line_id FROM deals d
    WHERE @scope_type::text = 'deal' AND d.workspace_id = @workspace_id::uuid AND d.id = @scope_id::uuid AND d.deleted_at IS NULL
    UNION ALL
    SELECT l.business_line_id FROM leads l
    WHERE @scope_type::text = 'lead' AND l.workspace_id = @workspace_id::uuid AND l.id = @scope_id::uuid AND l.deleted_at IS NULL
    UNION ALL
    SELECT NULL::uuid FROM people pe
    WHERE @scope_type::text = 'person' AND pe.workspace_id = @workspace_id::uuid AND pe.id = @scope_id::uuid AND pe.deleted_at IS NULL
    UNION ALL
    SELECT NULL::uuid FROM organisations o
    WHERE @scope_type::text = 'organisation' AND o.workspace_id = @workspace_id::uuid AND o.id = @scope_id::uuid AND o.deleted_at IS NULL
) AS s
LIMIT 1;

-- name: InsertInsight :exec
INSERT INTO insights (workspace_id, id, agent_id, title, body, scope_type, scope_id, business_lines, severity, suggestions)
VALUES (@workspace_id, @id, @agent_id, @title, @body, @scope_type, sqlc.narg(scope_id), @business_lines::uuid[], @severity, @suggestions);

-- name: GetInsight :one
-- The insight with its agent's name and the proposals its suggestions became, in their order.
SELECT sqlc.embed(insights), agents.name AS agent_name,
       coalesce((SELECT array_agg(p.id ORDER BY p.id) FROM proposals p
                 WHERE p.workspace_id = insights.workspace_id AND p.insight_id = insights.id), '{}')::uuid[] AS proposal_ids
FROM insights
JOIN agents ON agents.workspace_id = insights.workspace_id AND agents.id = insights.agent_id
WHERE insights.workspace_id = @workspace_id AND insights.id = @id;

-- name: LockInsight :one
-- The insight, locked until the transaction ends: what accepting or dismissing it reads, so of two
-- people deciding at once the second sees the first's decision.
SELECT * FROM insights
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: DecideInsight :execrows
-- Accepts or dismisses a new insight at the expected version; no row: decided already or changed.
UPDATE insights SET status = @status, decided_by = @decided_by, decided_at = @decided_at, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id AND status = 'new' AND version = @expected_version;

-- name: ListInsights :many
-- The insights of lines the reader may all work in (all_lines: any), newest first, after the cursor,
-- with their agent's name and the proposals their suggestions became.
SELECT sqlc.embed(insights), agents.name AS agent_name,
       coalesce((SELECT array_agg(p.id ORDER BY p.id) FROM proposals p
                 WHERE p.workspace_id = insights.workspace_id AND p.insight_id = insights.id), '{}')::uuid[] AS proposal_ids
FROM insights
JOIN agents ON agents.workspace_id = insights.workspace_id AND agents.id = insights.agent_id
WHERE insights.workspace_id = @workspace_id
  AND (@all_lines::boolean OR insights.business_lines <@ @lines::uuid[])
  AND (sqlc.narg(status)::text IS NULL OR insights.status = sqlc.narg(status)::text)
  AND (sqlc.narg(severity)::text IS NULL OR insights.severity = sqlc.narg(severity)::text)
  AND (sqlc.narg(agent_id)::uuid IS NULL OR insights.agent_id = sqlc.narg(agent_id)::uuid)
  AND (sqlc.narg(line)::uuid IS NULL OR sqlc.narg(line)::uuid = ANY (insights.business_lines))
  AND (sqlc.narg(scope_type)::text IS NULL OR insights.scope_type = sqlc.narg(scope_type)::text)
  AND (sqlc.narg(scope_id)::uuid IS NULL OR insights.scope_id = sqlc.narg(scope_id)::uuid)
  AND (sqlc.narg(before_created_at)::timestamptz IS NULL OR
       (insights.created_at, insights.id) < (sqlc.narg(before_created_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY insights.created_at DESC, insights.id DESC
LIMIT @max_rows;
