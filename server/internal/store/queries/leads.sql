-- Leads (docs/SPEC.md §3.5): package server/internal/lead.

-- name: CreateLead :one
INSERT INTO leads (
    workspace_id, id, business_line_id, title, source, target_pipeline_id, person_id, organisation_id, owner_id,
    attribution, tags, custom, created_by_kind, created_by_id)
VALUES (
    @workspace_id, @id, @business_line_id, @title, @source, sqlc.narg(target_pipeline_id), sqlc.narg(person_id),
    sqlc.narg(organisation_id), sqlc.narg(owner_id), @attribution, @tags, @custom, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: GetLead :one
SELECT * FROM leads
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockLead :one
-- The lead, locked until the transaction ends: a command that changes the lead reads it here.
SELECT * FROM leads
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateLead :one
UPDATE leads
SET title = @title, target_pipeline_id = sqlc.narg(target_pipeline_id), owner_id = sqlc.narg(owner_id), tags = @tags,
    custom = @custom, version = version + 1, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetLeadScore :one
UPDATE leads
SET score = sqlc.narg(score), score_by_kind = sqlc.narg(score_by_kind), score_by_id = sqlc.narg(score_by_id),
    version = version + 1, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetLeadStatus :one
-- A status change, with the fields the status ties (the CHECKs leads_converted and leads_disqualified).
UPDATE leads
SET status = @status, disqualify_reason = sqlc.narg(disqualify_reason), disqualify_note = @disqualify_note,
    converted_deal_id = sqlc.narg(converted_deal_id), version = version + 1, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetLeadDeleted :one
UPDATE leads
SET deleted_at = CASE WHEN @deleted::boolean THEN now() END, version = version + 1, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: FirstPipelineOfLine :one
-- The line's first pipeline in use, by position: where a conversion opens the deal when neither the
-- command nor the lead names one.
SELECT * FROM pipelines
WHERE workspace_id = @workspace_id AND business_line_id = @business_line_id AND archived_at IS NULL
ORDER BY position, id
LIMIT 1;

-- name: ListLeads :many
-- One page of the leads of the lines the reader may see, the new PQLs first, then newest first, after
-- the cursor (pql_first, created_at, id) when given. q is an ILIKE pattern matched against the title and
-- the names of the lead's person and organisation.
SELECT l.* FROM leads l
WHERE l.workspace_id = @workspace_id
  AND (@all_lines::boolean OR l.business_line_id = ANY (@lines::uuid[]))
  AND (@include_deleted::boolean OR l.deleted_at IS NULL)
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR l.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(status)::text IS NULL OR l.status = sqlc.narg(status))
  AND (sqlc.narg(source)::text IS NULL OR l.source = sqlc.narg(source))
  AND (sqlc.narg(pql)::boolean IS NULL OR (l.pql_score IS NOT NULL) = sqlc.narg(pql))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR l.owner_id = sqlc.narg(owner_id))
  AND (sqlc.narg(person_id)::uuid IS NULL OR l.person_id = sqlc.narg(person_id))
  AND (sqlc.narg(organisation_id)::uuid IS NULL OR l.organisation_id = sqlc.narg(organisation_id))
  AND (sqlc.narg(q)::text IS NULL OR l.title ILIKE sqlc.narg(q)
       OR EXISTS (SELECT FROM people p WHERE p.workspace_id = l.workspace_id AND p.id = l.person_id AND p.name ILIKE sqlc.narg(q))
       OR EXISTS (SELECT FROM organisations o
                  WHERE o.workspace_id = l.workspace_id AND o.id = l.organisation_id AND o.name ILIKE sqlc.narg(q)))
  AND (sqlc.narg(after_at)::timestamptz IS NULL
       OR ((l.status = 'new' AND l.pql_score IS NOT NULL), l.created_at, l.id)
          < (@after_pql::boolean, sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY (l.status = 'new' AND l.pql_score IS NOT NULL) DESC, l.created_at DESC, l.id DESC
LIMIT @row_limit;

-- name: LeadContacts :many
-- The people and organisations of leads as a lead shows them, deleted or not: the name, the main email
-- address or domain (empty when none) and whether deleted.
SELECT 'person'::text AS type, p.id, p.name,
       coalesce((SELECT e.email FROM person_emails e
                 WHERE e.workspace_id = p.workspace_id AND e.person_id = p.id
                 ORDER BY e.position LIMIT 1), '')::text AS detail,
       (p.deleted_at IS NOT NULL)::boolean AS deleted
FROM people p
WHERE p.workspace_id = @workspace_id AND p.id = ANY (@people::uuid[])
UNION ALL
SELECT 'organisation'::text, o.id, o.name,
       coalesce((SELECT d.domain FROM organisation_domains d
                 WHERE d.workspace_id = o.workspace_id AND d.organisation_id = o.id
                 ORDER BY d.position LIMIT 1), '')::text,
       (o.deleted_at IS NOT NULL)::boolean
FROM organisations o
WHERE o.workspace_id = @workspace_id AND o.id = ANY (@organisations::uuid[]);

-- name: CountLeads :many
-- The leads (not deleted) of the lines the reader may see, counted per line and status, with how many
-- of them are PQLs.
SELECT l.business_line_id, l.status, count(*)::bigint AS leads, count(*) FILTER (WHERE l.pql_score IS NOT NULL)::bigint AS pql
FROM leads l
WHERE l.workspace_id = @workspace_id AND l.deleted_at IS NULL
  AND (@all_lines::boolean OR l.business_line_id = ANY (@lines::uuid[]))
GROUP BY l.business_line_id, l.status
ORDER BY l.business_line_id, l.status;
