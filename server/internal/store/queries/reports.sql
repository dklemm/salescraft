-- Reports (docs/SPEC.md §3.16): package server/internal/report. Each report reads in one read-only
-- REPEATABLE READ tenant transaction (store.ReadTenant), so its rows, totals and names agree.

-- name: ReportBegin :one
-- Starts a report's transaction: its statement timeout, for this transaction only (set_config with
-- is_local, as SET LOCAL), and the moment the report is as of (the transaction's start).
SELECT set_config('statement_timeout', @timeout::text, true)::text AS timeout, now()::timestamptz AS as_of;

-- name: ReportPipeline :many
-- The open deals (not deleted) of the lines the reader may see, narrowed by line, pipeline and owner,
-- counted and summed per line, pipeline, stage, owner, currency and value kind (arr for saas_sales
-- deals, contract for the others): the finest grouping, which the report adds up to the one asked
-- for. A deal is unpriced while its value lacks a motion field (deal.Value's Incomplete). The sums are
-- numeric, sent as text: Go checks them against what the API answers exactly.
SELECT d.business_line_id, d.pipeline_id, d.stage_id, d.owner_id, d.currency,
    (CASE WHEN d.motion_type = 'saas_sales' THEN 'arr' ELSE 'contract' END)::text AS kind,
    count(*)::bigint AS deals,
    (count(*) FILTER (WHERE CASE d.motion_type
        WHEN 'consulting' THEN CASE d.fee_type
            WHEN 'fixed' THEN d.fixed_fee_minor IS NULL
            WHEN 'time_and_materials' THEN d.rate_minor IS NULL OR d.estimated_units IS NULL
            WHEN 'retainer' THEN d.monthly_fee_minor IS NULL OR d.retainer_months IS NULL
            ELSE true END
        WHEN 'saas_sales' THEN d.mrr_minor IS NULL
        ELSE d.amount_minor IS NULL END))::bigint AS unpriced,
    sum(d.value_minor)::text AS total_minor,
    sum(money_mul_round_pct(d.value_minor, s.win_probability))::text AS weighted_minor
FROM deals d
JOIN stages s ON s.workspace_id = d.workspace_id AND s.id = d.stage_id
WHERE d.workspace_id = @workspace_id AND d.status = 'open' AND d.deleted_at IS NULL
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(pipeline_id)::uuid IS NULL OR d.pipeline_id = sqlc.narg(pipeline_id))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
GROUP BY d.business_line_id, d.pipeline_id, d.stage_id, d.owner_id, d.currency,
    (CASE WHEN d.motion_type = 'saas_sales' THEN 'arr' ELSE 'contract' END);

-- name: ReportBusinessLines :many
-- The names of the workspace's business lines among ids, archived ones included.
SELECT id, name FROM business_lines
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: ReportPipelines :many
-- The names, lines and positions of the workspace's pipelines among ids, archived ones included.
SELECT id, business_line_id, name, position FROM pipelines
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: ReportMembers :many
-- The names of the workspace's members among the user ids.
SELECT m.user_id, u.name FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.workspace_id = @workspace_id AND m.user_id = ANY (@ids::uuid[]);
