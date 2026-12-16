-- Analysis queries (docs/SPEC.md §3.13, "Analysis tools"): package server/internal/analysis. Each reads
-- in one read-only REPEATABLE READ tenant transaction (store.ReadTenant), scoped to the lines the
-- reader may see.

-- name: AnalysisHistory :many
-- One page of the event log, newest first, after the cursor (after_at, after_id) when given: the
-- events naming the entity (entity: a one-element JSON array [{"type", "id"}], NULL for any), that
-- occurred in [since, until) (either NULL: unbounded), of the actor kind, the actor and the command
-- when given. An event naming a line the reader may not see is left out, as on a timeline.
SELECT e.* FROM events e
WHERE e.workspace_id = @workspace_id
  AND (sqlc.narg(entity)::jsonb IS NULL OR e.entities @> sqlc.narg(entity)::jsonb)
  AND (sqlc.narg(since)::timestamptz IS NULL OR e.occurred_at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR e.occurred_at < sqlc.narg(until)::timestamptz)
  AND (sqlc.narg(actor_kind)::text IS NULL OR e.actor_kind = sqlc.narg(actor_kind)::text)
  AND (sqlc.narg(actor_id)::uuid IS NULL OR e.actor_id = sqlc.narg(actor_id)::uuid)
  AND (sqlc.narg(command)::text IS NULL OR e.command = sqlc.narg(command)::text)
  AND (@all_lines::boolean OR NOT EXISTS (
        SELECT FROM event_lines el
        WHERE el.workspace_id = e.workspace_id AND el.event_id = e.id AND NOT (el.business_line_id = ANY (@lines::uuid[]))))
  AND (sqlc.narg(after_at)::timestamptz IS NULL OR (e.occurred_at, e.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY e.occurred_at DESC, e.id DESC
LIMIT @row_limit;

-- name: AnalysisOpenDeals :many
-- The open deals (not deleted) of the lines the reader may see, narrowed by line, pipeline and owner,
-- the longest untouched first, at most row_limit: what stale_records checks for rotting and a missing
-- next activity, with what it answers of each.
SELECT d.id, d.title, d.business_line_id, d.pipeline_id, d.stage_id, d.owner_id, d.currency, d.value_minor,
       d.touched_at, s.rotting_days,
       EXISTS (SELECT FROM activities a
               WHERE a.workspace_id = d.workspace_id AND a.deal_id = d.id AND a.done_at IS NULL AND a.deleted_at IS NULL)::boolean AS has_open_activity
FROM deals d
JOIN stages s ON s.workspace_id = d.workspace_id AND s.id = d.stage_id
WHERE d.workspace_id = @workspace_id AND d.status = 'open' AND d.deleted_at IS NULL
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(pipeline_id)::uuid IS NULL OR d.pipeline_id = sqlc.narg(pipeline_id))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
ORDER BY d.touched_at, d.id
LIMIT @row_limit;

-- name: AnalysisDormantCustomers :many
-- The customer relationships (not deleted, of a person or an organisation not deleted) of the lines
-- the reader may see, narrowed by line and owner, last touched before the cutoff, the longest untouched
-- first, at most row_limit. A relationship is touched when it is created, when an activity (not
-- deleted) linked to its person or organisation, or to one of their deals in its line, is created or
-- done, and when one of those deals (not deleted) is created, enters a stage, is touched (R-3.6.11),
-- won or lost. A person's deals are those they are on; an organisation's, those it is the organisation
-- of.
WITH rel AS (
    SELECT r.id, r.business_line_id, r.person_id, r.organisation_id, r.owner_id, r.created_at,
           coalesce(p.name, o.name)::text AS subject_name
    FROM relationships r
    LEFT JOIN people p ON p.workspace_id = r.workspace_id AND p.id = r.person_id
    LEFT JOIN organisations o ON o.workspace_id = r.workspace_id AND o.id = r.organisation_id
    WHERE r.workspace_id = @workspace_id AND r.status = 'customer' AND r.deleted_at IS NULL
      AND p.deleted_at IS NULL AND o.deleted_at IS NULL
      AND (@all_lines::boolean OR r.business_line_id = ANY (@lines::uuid[]))
      AND (sqlc.narg(business_line_id)::uuid IS NULL OR r.business_line_id = sqlc.narg(business_line_id))
      AND (sqlc.narg(owner_id)::uuid IS NULL OR r.owner_id = sqlc.narg(owner_id))
), touched AS (
    SELECT rel.*, greatest(rel.created_at, subject_acts.at, deal_touch.at)::timestamptz AS last_touched_at
    FROM rel
    LEFT JOIN LATERAL (
        SELECT max(greatest(a.created_at, a.done_at)) AS at FROM activities a
        WHERE a.workspace_id = @workspace_id AND a.deleted_at IS NULL
          AND (a.business_line_id IS NULL OR a.business_line_id = rel.business_line_id)
          AND (a.person_id = rel.person_id OR a.organisation_id = rel.organisation_id)
    ) subject_acts ON true
    LEFT JOIN LATERAL (
        -- The subject's deals in the line, each reached through its own index (deals_organisation,
        -- deal_people_person), never by walking the line's deals; their activities through
        -- activities_deal.
        SELECT max(greatest(sd.created_at, sd.stage_entered_at, sd.touched_at, sd.won_at, sd.lost_at, da.at)) AS at
        FROM (
            SELECT d.id, d.created_at, d.stage_entered_at, d.touched_at, d.won_at, d.lost_at FROM deals d
            WHERE d.workspace_id = @workspace_id AND d.organisation_id = rel.organisation_id
              AND d.business_line_id = rel.business_line_id AND d.deleted_at IS NULL
            UNION ALL
            SELECT d.id, d.created_at, d.stage_entered_at, d.touched_at, d.won_at, d.lost_at FROM deal_people dp
            JOIN deals d ON d.workspace_id = dp.workspace_id AND d.id = dp.deal_id
            WHERE dp.workspace_id = @workspace_id AND dp.person_id = rel.person_id
              AND d.business_line_id = rel.business_line_id AND d.deleted_at IS NULL
        ) sd
        LEFT JOIN LATERAL (
            SELECT max(greatest(a.created_at, a.done_at)) AS at FROM activities a
            WHERE a.workspace_id = @workspace_id AND a.deal_id = sd.id AND a.deleted_at IS NULL
        ) da ON true
    ) deal_touch ON true
)
SELECT t.id, t.business_line_id, t.person_id, t.organisation_id, t.owner_id, t.subject_name, t.last_touched_at
FROM touched t
WHERE t.last_touched_at < @cutoff::timestamptz
ORDER BY t.last_touched_at, t.id
LIMIT @row_limit;

-- name: AnalysisStageStays :many
-- The stays of the deals (not deleted) now in the pipeline, of the lines the reader may see, narrowed
-- by owner, in the pipeline's stages, that ended in [period_start, period_end): per stage, how many and
-- their lengths in microseconds, ascending (exact: epochs are numeric). A stay begins when the deal
-- enters the stage (deal_stage_changes) and ends when it enters the next one or, for its last stay,
-- when it was won or lost; the last stay of an open deal has not ended. A stay that would end before it
-- began (a closed deal moved after its close) is left out.
WITH stays AS (
    SELECT c.to_stage_id AS stage_id, c.changed_at AS started,
           coalesce(lead(c.changed_at) OVER (PARTITION BY c.deal_id ORDER BY c.changed_at, c.id),
                    CASE d.status WHEN 'won' THEN d.won_at WHEN 'lost' THEN d.lost_at END) AS ended
    FROM deal_stage_changes c
    JOIN deals d ON d.workspace_id = c.workspace_id AND d.id = c.deal_id
    WHERE c.workspace_id = @workspace_id AND d.pipeline_id = @pipeline_id AND d.deleted_at IS NULL
      AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
      AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
)
SELECT s.stage_id,
       array_agg(((extract(epoch FROM s.ended) - extract(epoch FROM s.started)) * 1000000)::bigint
                 ORDER BY s.ended - s.started)::bigint[] AS micros
FROM stays s
JOIN stages st ON st.workspace_id = @workspace_id AND st.id = s.stage_id AND st.pipeline_id = @pipeline_id
WHERE s.ended >= @period_start::timestamptz AND s.ended < @period_end::timestamptz AND s.ended >= s.started
GROUP BY s.stage_id;

-- name: AnalyticsSchemaColumns :many
-- The views of the schema analytics (the query tool's, migration 28), each column with its type and
-- the views' and columns' comments, by view name and column order: from the catalog, so the
-- description is always the views as they are.
SELECT c.relname::text AS view_name, coalesce(obj_description(c.oid, 'pg_class'), '')::text AS view_description,
       a.attname::text AS column_name, format_type(a.atttypid, a.atttypmod)::text AS column_type,
       coalesce(col_description(c.oid, a.attnum), '')::text AS column_description
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
WHERE n.nspname = 'analytics' AND c.relkind = 'v' AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY c.relname, a.attnum;
