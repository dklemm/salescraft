-- Reports (docs/SPEC.md §3.16): package server/internal/report. Each report reads in one read-only
-- REPEATABLE READ tenant transaction (store.ReadTenant), so its rows, totals and names agree.

-- name: ReportBegin :one
-- Starts a report's transaction: its statement timeout, for this transaction only (set_config with
-- is_local, as SET LOCAL), and the moment the report is as of (the transaction's start).
SELECT set_config('statement_timeout', @timeout::text, true)::text AS timeout, now()::timestamptz AS as_of;

-- name: ReportDeals :many
-- The deals (not deleted) of the lines the reader may see whose status is among statuses, narrowed by
-- line, pipeline and owner, the won and lost ones only when they closed in [closed_start, closed_end):
-- counted and summed per line, pipeline, stage, owner, currency, value kind (arr for saas_sales deals,
-- contract for the others), status, lost reason and where they fall in the period. That is the finest
-- grouping, which each report adds up to the one asked for. close_bucket is the bucket of the expected
-- close date among close_edges (the buckets' first days, then the day after the period: 1 for the
-- first bucket, 0 before it, the number of edges after the last; -1 without a date), overdue whether
-- that date is before today; closed_bucket the bucket of the close time among closed_edges (0 for open
-- deals). A deal is unpriced while its value lacks a motion field (deal.Value's Incomplete). The sums
-- are numeric, sent as text: Go checks them against what the API answers exactly. Only open deals are
-- weighted (a closed deal's weighted sum is 0).
SELECT d.business_line_id, d.pipeline_id, d.stage_id, d.owner_id, d.currency,
    (CASE WHEN d.motion_type = 'saas_sales' THEN 'arr' ELSE 'contract' END)::text AS kind,
    d.status, d.lost_reason_id,
    coalesce(width_bucket(d.expected_close_date, @close_edges::date[]), -1)::integer AS close_bucket,
    coalesce(d.expected_close_date < @today::date, false)::boolean AS overdue,
    coalesce(width_bucket(coalesce(d.won_at, d.lost_at), @closed_edges::timestamptz[]), 0)::integer AS closed_bucket,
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
    coalesce(sum(money_mul_round_pct(d.value_minor, s.win_probability)) FILTER (WHERE d.status = 'open'), 0)::text AS weighted_minor
FROM deals d
JOIN stages s ON s.workspace_id = d.workspace_id AND s.id = d.stage_id
WHERE d.workspace_id = @workspace_id AND d.deleted_at IS NULL AND d.status = ANY (@statuses::text[])
  AND (d.status = 'open' OR (coalesce(d.won_at, d.lost_at) >= @closed_start::timestamptz AND coalesce(d.won_at, d.lost_at) < @closed_end::timestamptz))
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(pipeline_id)::uuid IS NULL OR d.pipeline_id = sqlc.narg(pipeline_id))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
GROUP BY d.business_line_id, d.pipeline_id, d.stage_id, d.owner_id, d.currency,
    (CASE WHEN d.motion_type = 'saas_sales' THEN 'arr' ELSE 'contract' END), d.status, d.lost_reason_id,
    close_bucket, overdue, closed_bucket;

-- name: ReportSalesCycles :many
-- The sales cycles of the won deals (not deleted) of the lines the reader may see, narrowed by line,
-- pipeline and owner, won in [closed_start, closed_end): each deal's close time minus its creation, in
-- microseconds (exact: epochs are numeric). Per grouping set (all of them; by group, the row the
-- report's group_by keys them to; by bucket of the close time among closed_edges; by both): the count,
-- the sum, and the two middle values (percentile_disc(0.5) ascending is the lower middle, descending
-- the upper; equal for an odd count), whose mean is the median percentile_cont(0.5) gives, without its
-- floating point. grouped and bucketed tell which set a row is of; grp is the nil id where it is NULL
-- (the deals without an owner, or a set without the group), bucket 0 in a set without buckets. Without
-- won deals the set of all of them is one row of count 0 (its sum and middles 0).
WITH won AS (
    SELECT (CASE @group_by::text
            WHEN 'pipeline' THEN d.pipeline_id
            WHEN 'businessLine' THEN d.business_line_id
            WHEN 'owner' THEN d.owner_id END)::uuid AS grp,
        coalesce(width_bucket(d.won_at, @closed_edges::timestamptz[]), 0)::integer AS bucket,
        ((extract(epoch FROM d.won_at) - extract(epoch FROM d.created_at)) * 1000000)::bigint AS micros
    FROM deals d
    WHERE d.workspace_id = @workspace_id AND d.deleted_at IS NULL AND d.status = 'won'
      AND d.won_at >= @closed_start::timestamptz AND d.won_at < @closed_end::timestamptz
      AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
      AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
      AND (sqlc.narg(pipeline_id)::uuid IS NULL OR d.pipeline_id = sqlc.narg(pipeline_id))
      AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
)
SELECT coalesce(grp, '00000000-0000-0000-0000-000000000000')::uuid AS grp, coalesce(bucket, 0)::integer AS bucket,
    (GROUPING(grp) = 0)::boolean AS grouped, (GROUPING(bucket) = 0)::boolean AS bucketed,
    count(*)::bigint AS deals, coalesce(sum(micros), 0)::text AS sum_micros,
    coalesce(percentile_disc(0.5) WITHIN GROUP (ORDER BY micros), 0)::bigint AS lower_micros,
    coalesce(percentile_disc(0.5) WITHIN GROUP (ORDER BY micros DESC), 0)::bigint AS upper_micros
FROM won
GROUP BY GROUPING SETS ((), (grp), (bucket), (grp, bucket));

-- name: ReportLostReasons :many
-- The labels, positions and archive times of the workspace's lost reasons among ids, archived ones
-- included.
SELECT id, label, position, archived_at FROM lost_reasons
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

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

-- name: ReportFunnel :many
-- The stage funnel of a pipeline (docs/SPEC.md R-3.16.11): the deals (not deleted) now in the pipeline,
-- of the lines the reader may see, narrowed by line and owner, whose first entry into one of the
-- pipeline's stages is in [period_start, period_end) (the cohort), counted by reach and status. A
-- deal's entries are the stages its recorded stage changes entered, at their times, and the stage it
-- was created in, at its creation: the first change's from stage, or its stage when no change is
-- recorded (crm-core records creation as a change from none, so then the first change gives it).
-- Entries into stages of another pipeline, or since deleted, do not count. Its reach is the highest
-- current position among the pipeline's stages it entered; a won deal reaches the last. One pass over
-- each deal's changes (the first entry and the highest stage they entered here, and the first
-- change's from stage), then its creation entry; least and greatest ignore what is NULL.
WITH stage AS (
    SELECT s.id, s.position FROM stages s
    WHERE s.workspace_id = @workspace_id AND s.pipeline_id = @pipeline_id
), moves AS (
    SELECT d.status, d.created_at,
        (CASE WHEN count(c.id) = 0 THEN d.stage_id ELSE (array_agg(c.from_stage_id ORDER BY c.changed_at, c.id))[1] END) AS created_in,
        min(c.changed_at) FILTER (WHERE s.id IS NOT NULL) AS first_at,
        max(s.position) AS reach
    FROM deals d
    LEFT JOIN deal_stage_changes c ON c.workspace_id = d.workspace_id AND c.deal_id = d.id
    LEFT JOIN stage s ON s.id = c.to_stage_id
    WHERE d.workspace_id = @workspace_id AND d.pipeline_id = @pipeline_id AND d.deleted_at IS NULL
      AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
      AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
      AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
    GROUP BY d.workspace_id, d.id
), entered AS (
    SELECT m.status,
        least(m.first_at, CASE WHEN created.id IS NOT NULL THEN m.created_at END) AS first_at,
        greatest(m.reach, created.position) AS reach
    FROM moves m
    LEFT JOIN stage created ON created.id = m.created_in
)
SELECT (CASE WHEN e.status = 'won' THEN (SELECT max(stage.position) FROM stage) ELSE e.reach END)::integer AS reach,
    e.status, count(*)::bigint AS deals
FROM entered e
WHERE e.first_at >= @period_start::timestamptz AND e.first_at < @period_end::timestamptz
GROUP BY 1, e.status;

-- name: ReportLeads :many
-- The leads (not deleted) of the lines the reader may see, narrowed by line, created in
-- [period_start, period_end), counted by source and current status (docs/SPEC.md R-3.16.11).
SELECT l.source, l.status, count(*)::bigint AS leads
FROM leads l
WHERE l.workspace_id = @workspace_id AND l.deleted_at IS NULL
  AND l.created_at >= @period_start::timestamptz AND l.created_at < @period_end::timestamptz
  AND (@all_lines::boolean OR l.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR l.business_line_id = sqlc.narg(business_line_id))
GROUP BY l.source, l.status;

-- name: ReportDealList :many
-- The deals behind a figure (docs/SPEC.md R-3.16.12): the deals (not deleted) of the lines the reader
-- may see whose status is among statuses, narrowed by line, pipeline, stage, owner (or only those
-- without one), currency, value kind (as ReportDeals: arr for saas_sales deals, contract for the
-- others) and lost reason; the won and lost ones only when they closed in [closed_start, closed_end)
-- when that is given; those with an expected close date in [expected_from, expected_end) when either
-- is given, or without one when undated. With cohort_pipeline_id, only the deals of the funnel's
-- cohort of that pipeline (ReportFunnel: first entry in [cohort_start, cohort_end)) whose reach is
-- min_reach or further. Largest value first, then newest; at most row_limit.
WITH stage AS (
    SELECT s.id, s.position FROM stages s
    WHERE s.workspace_id = @workspace_id AND s.pipeline_id = sqlc.narg(cohort_pipeline_id)::uuid
), moves AS (
    SELECT d.id, d.status, d.created_at,
        (CASE WHEN count(c.id) = 0 THEN d.stage_id ELSE (array_agg(c.from_stage_id ORDER BY c.changed_at, c.id))[1] END) AS created_in,
        min(c.changed_at) FILTER (WHERE s.id IS NOT NULL) AS first_at,
        max(s.position) AS reach
    FROM deals d
    LEFT JOIN deal_stage_changes c ON c.workspace_id = d.workspace_id AND c.deal_id = d.id
    LEFT JOIN stage s ON s.id = c.to_stage_id
    WHERE d.workspace_id = @workspace_id AND d.pipeline_id = sqlc.narg(cohort_pipeline_id)::uuid AND d.deleted_at IS NULL
    GROUP BY d.workspace_id, d.id
), cohort AS (
    SELECT m.id,
        least(m.first_at, CASE WHEN created.id IS NOT NULL THEN m.created_at END) AS first_at,
        (CASE WHEN m.status = 'won' THEN (SELECT max(stage.position) FROM stage) ELSE greatest(m.reach, created.position) END) AS reach
    FROM moves m
    LEFT JOIN stage created ON created.id = m.created_in
)
SELECT d.* FROM deals d
WHERE d.workspace_id = @workspace_id AND d.deleted_at IS NULL AND d.status = ANY (@statuses::text[])
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(pipeline_id)::uuid IS NULL OR d.pipeline_id = sqlc.narg(pipeline_id))
  AND (sqlc.narg(stage_id)::uuid IS NULL OR d.stage_id = sqlc.narg(stage_id))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
  AND (NOT @unowned::boolean OR d.owner_id IS NULL)
  AND (sqlc.narg(currency)::text IS NULL OR d.currency = sqlc.narg(currency))
  AND (sqlc.narg(kind)::text IS NULL OR (CASE WHEN d.motion_type = 'saas_sales' THEN 'arr' ELSE 'contract' END) = sqlc.narg(kind))
  AND (sqlc.narg(lost_reason_id)::uuid IS NULL OR d.lost_reason_id = sqlc.narg(lost_reason_id))
  AND (sqlc.narg(closed_start)::timestamptz IS NULL OR (coalesce(d.won_at, d.lost_at) >= sqlc.narg(closed_start) AND coalesce(d.won_at, d.lost_at) < sqlc.narg(closed_end)::timestamptz))
  AND (sqlc.narg(expected_from)::date IS NULL OR d.expected_close_date >= sqlc.narg(expected_from))
  AND (sqlc.narg(expected_end)::date IS NULL OR d.expected_close_date < sqlc.narg(expected_end))
  AND (NOT @undated::boolean OR d.expected_close_date IS NULL)
  AND (sqlc.narg(cohort_pipeline_id)::uuid IS NULL OR d.id IN (
        SELECT cohort.id FROM cohort
        WHERE cohort.first_at >= @cohort_start::timestamptz AND cohort.first_at < @cohort_end::timestamptz AND cohort.reach >= @min_reach::integer))
ORDER BY d.value_minor DESC, d.id DESC
LIMIT @row_limit;
