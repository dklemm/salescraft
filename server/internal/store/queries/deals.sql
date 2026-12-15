-- Deals, their people and their stage history (docs/SPEC.md §3.4, §3.6): package server/internal/deal.

-- name: SharePipeline :one
-- The pipeline, share-locked until the transaction ends: a deal command that adds a deal to it or
-- changes one of its deals reads it here, so its stages are not changed, reordered or deleted meanwhile.
SELECT * FROM pipelines
WHERE workspace_id = @workspace_id AND id = @id
FOR SHARE;

-- name: GetPipeline :one
SELECT * FROM pipelines
WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetStage :one
SELECT * FROM stages
WHERE workspace_id = @workspace_id AND id = @id;

-- name: FirstStage :one
-- The first stage of the pipeline.
SELECT * FROM stages
WHERE workspace_id = @workspace_id AND pipeline_id = @pipeline_id
ORDER BY position
LIMIT 1;

-- name: ShareProduct :one
-- The product, share-locked until the transaction ends, so it is not archived while a deal takes it.
SELECT * FROM products
WHERE workspace_id = @workspace_id AND id = @id
FOR SHARE;

-- name: ShareLostReason :one
-- The lost reason, share-locked until the transaction ends, so it is not archived while a deal takes it.
SELECT * FROM lost_reasons
WHERE workspace_id = @workspace_id AND id = @id
FOR SHARE;

-- name: LockDealColumn :exec
-- Serialises the commands that rank deals in one stage until the transaction ends: two deals put at
-- the top of a column at once never get the same key.
SELECT pg_advisory_xact_lock(hashtextextended('deal-column:' || sqlc.arg(workspace_id)::uuid::text || ':' || sqlc.arg(stage_id)::uuid::text, 0));

-- name: ColumnRanks :many
-- The open deals of the stage (not deleted), in board order.
SELECT id, rank FROM deals
WHERE workspace_id = @workspace_id AND stage_id = @stage_id AND status = 'open' AND deleted_at IS NULL
ORDER BY rank, id;

-- name: SetDealRanks :exec
-- Gives the deals the ranks side by side with them (a column rebalanced).
UPDATE deals d SET rank = r.rank
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS i (id, ord)
JOIN unnest(@ranks::text[]) WITH ORDINALITY AS r (rank, ord) ON r.ord = i.ord
WHERE d.workspace_id = @workspace_id AND d.id = i.id;

-- name: CreateDeal :one
INSERT INTO deals (
    workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, organisation_id, owner_id,
    expected_close_date, currency, value_minor,
    fee_type, fixed_fee_minor, rate_minor, rate_unit, estimated_units, monthly_fee_minor, retainer_months, expected_start,
    product_id, plan, seats, mrr_minor, term_months, trial_start, trial_end, amount_minor,
    tags, custom, rank, created_by_kind, created_by_id)
VALUES (
    @workspace_id, @id, @business_line_id, @pipeline_id, @stage_id, @motion_type, @title, sqlc.narg(organisation_id), sqlc.narg(owner_id),
    sqlc.narg(expected_close_date), @currency, @value_minor,
    sqlc.narg(fee_type), sqlc.narg(fixed_fee_minor), sqlc.narg(rate_minor), sqlc.narg(rate_unit), sqlc.narg(estimated_units),
    sqlc.narg(monthly_fee_minor), sqlc.narg(retainer_months), sqlc.narg(expected_start),
    sqlc.narg(product_id), sqlc.narg(plan), sqlc.narg(seats), sqlc.narg(mrr_minor), sqlc.narg(term_months),
    sqlc.narg(trial_start), sqlc.narg(trial_end), sqlc.narg(amount_minor),
    @tags, @custom, @rank, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: GetDeal :one
SELECT * FROM deals
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockDeal :one
-- The deal, locked until the transaction ends: a command that changes the deal reads it here.
SELECT * FROM deals
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateDeal :one
-- The deal's own fields and motion fields, with a new version.
UPDATE deals SET title = @title, organisation_id = sqlc.narg(organisation_id), owner_id = sqlc.narg(owner_id),
                 expected_close_date = sqlc.narg(expected_close_date), currency = @currency, value_minor = @value_minor,
                 fee_type = sqlc.narg(fee_type), fixed_fee_minor = sqlc.narg(fixed_fee_minor), rate_minor = sqlc.narg(rate_minor),
                 rate_unit = sqlc.narg(rate_unit), estimated_units = sqlc.narg(estimated_units),
                 monthly_fee_minor = sqlc.narg(monthly_fee_minor), retainer_months = sqlc.narg(retainer_months),
                 expected_start = sqlc.narg(expected_start), product_id = sqlc.narg(product_id), plan = sqlc.narg(plan),
                 seats = sqlc.narg(seats), mrr_minor = sqlc.narg(mrr_minor), term_months = sqlc.narg(term_months),
                 trial_start = sqlc.narg(trial_start), trial_end = sqlc.narg(trial_end), amount_minor = sqlc.narg(amount_minor),
                 tags = @tags, custom = @custom, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: MoveDeal :one
-- Puts the deal at the rank in the stage (of the pipeline). Entering another stage sets when it
-- entered it and touches the deal.
UPDATE deals SET pipeline_id = @pipeline_id, stage_id = @stage_id, rank = @rank,
                 stage_entered_at = CASE WHEN stage_id = @stage_id THEN stage_entered_at ELSE now() END,
                 touched_at = CASE WHEN stage_id = @stage_id THEN touched_at ELSE now() END,
                 version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetDealStatus :one
-- Opens, wins or loses the deal: won_at or lost_at is now for the status it gets, the lost reason and
-- comment only for lost. rank is its place on the board once open.
UPDATE deals SET status = @status::text, rank = @rank,
                 won_at = CASE WHEN @status::text = 'won' THEN now() END,
                 lost_at = CASE WHEN @status::text = 'lost' THEN now() END,
                 lost_reason_id = sqlc.narg(lost_reason_id), lost_comment = @lost_comment,
                 version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetDealDeleted :one
-- Deletes the deal (now) or restores it, at the rank it then has.
UPDATE deals SET deleted_at = CASE WHEN @deleted::boolean THEN now() END, rank = @rank, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: TouchDeal :one
-- A new version of the deal: its people changed.
UPDATE deals SET version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: MoveStageDeals :many
-- Moves every deal of stage from_stage_id (deleted and closed ones too) to stage to_stage_id of the
-- same pipeline: they enter it now. The order of the rows answered is unspecified: callers sort.
UPDATE deals SET stage_id = @to_stage_id, stage_entered_at = now(), touched_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND stage_id = @from_stage_id
RETURNING id, status, deleted_at, rank;

-- name: InsertStageChanges :exec
-- A stage change per deal: each entered to_stage_id (from from_stage_id, NULL for a new deal), at
-- changed_at: the command layer's time for a dated run (demo data), else NULL: the transaction's start
-- (now()), as the deal's stage_entered_at.
INSERT INTO deal_stage_changes (workspace_id, id, deal_id, from_stage_id, to_stage_id, actor_kind, actor_id, changed_at)
SELECT @workspace_id::uuid, c.id, d.deal_id, sqlc.narg(from_stage_id)::uuid, @to_stage_id::uuid, @actor_kind::text, sqlc.narg(actor_id)::uuid,
       coalesce(sqlc.narg(changed_at)::timestamptz, now())
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS c (id, ord)
JOIN unnest(@deal_ids::uuid[]) WITH ORDINALITY AS d (deal_id, ord) ON d.ord = c.ord;

-- name: ListStageChanges :many
-- The stages the deal entered, oldest first.
SELECT * FROM deal_stage_changes
WHERE workspace_id = @workspace_id AND deal_id = @deal_id
ORDER BY changed_at, id;

-- name: UpsertDealPerson :one
-- Adds the person to the deal with the role, or changes their role. Answers the role they had before
-- ('' when new).
WITH old AS (
    SELECT dp.role FROM deal_people dp
    WHERE dp.workspace_id = @workspace_id AND dp.deal_id = @deal_id AND dp.person_id = @person_id
), up AS (
    INSERT INTO deal_people (workspace_id, deal_id, person_id, role)
    VALUES (@workspace_id, @deal_id, @person_id, @role)
    ON CONFLICT (workspace_id, deal_id, person_id) DO UPDATE SET role = excluded.role
    RETURNING deal_people.person_id
)
SELECT coalesce((SELECT role FROM old), '')::text AS old_role FROM up;

-- name: DeleteDealPerson :one
DELETE FROM deal_people
WHERE workspace_id = @workspace_id AND deal_id = @deal_id AND person_id = @person_id
RETURNING role;

-- name: ListDealPeople :many
-- The people of the deals (deleted people too: they show as such), in the order they were added.
SELECT dp.deal_id, dp.person_id, dp.role, p.name, p.deleted_at
FROM deal_people dp JOIN people p ON p.workspace_id = dp.workspace_id AND p.id = dp.person_id
WHERE dp.workspace_id = @workspace_id AND dp.deal_id = ANY (@deal_ids::uuid[])
ORDER BY dp.deal_id, dp.created_at, dp.person_id;

-- name: DealContext :many
-- What a deal's answer shows besides its own row, per deal: its stage's win probability and rotting
-- threshold (NULL: never) and its organisation's name ('' without one).
SELECT d.id, s.win_probability, s.rotting_days, coalesce(o.name, '')::text AS organisation_name
FROM deals d
JOIN stages s ON s.workspace_id = d.workspace_id AND s.id = d.stage_id
LEFT JOIN organisations o ON o.workspace_id = d.workspace_id AND o.id = d.organisation_id
WHERE d.workspace_id = @workspace_id AND d.id = ANY (@ids::uuid[]);

-- name: ListDeals :many
-- One page of the deals of the lines the reader may see, newest first, after the cursor's id when
-- given; deleted ones only when asked for. tags (lower-case) keeps the deals with every one of them.
SELECT d.* FROM deals d
WHERE d.workspace_id = @workspace_id
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (@include_deleted::boolean OR d.deleted_at IS NULL)
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(pipeline_id)::uuid IS NULL OR d.pipeline_id = sqlc.narg(pipeline_id))
  AND (sqlc.narg(stage_id)::uuid IS NULL OR d.stage_id = sqlc.narg(stage_id))
  AND (sqlc.narg(status)::text IS NULL OR d.status = sqlc.narg(status))
  AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
  AND (sqlc.narg(organisation_id)::uuid IS NULL OR d.organisation_id = sqlc.narg(organisation_id))
  AND (sqlc.narg(person_id)::uuid IS NULL OR EXISTS (
        SELECT FROM deal_people dp WHERE dp.workspace_id = d.workspace_id AND dp.deal_id = d.id AND dp.person_id = sqlc.narg(person_id)))
  AND (cardinality(@tags::text[]) = 0 OR (SELECT array_agg(lower(t)) FROM unnest(d.tags) AS t) @> @tags::text[])
  AND (sqlc.narg(after_id)::uuid IS NULL OR d.id < sqlc.narg(after_id))
ORDER BY d.id DESC
LIMIT @row_limit;

-- name: BoardValues :many
-- The open deals (not deleted) of the pipeline that the board shows: their stage, currency and value,
-- for the counts and totals of its columns.
SELECT d.stage_id, d.currency, d.value_minor FROM deals d
WHERE d.workspace_id = @workspace_id AND d.pipeline_id = @pipeline_id AND d.status = 'open' AND d.deleted_at IS NULL
  AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
  AND (cardinality(@tags::text[]) = 0 OR (SELECT array_agg(lower(t)) FROM unnest(d.tags) AS t) @> @tags::text[]);

-- name: BoardCards :many
-- One page of a board column: the open deals (not deleted) of the stage in rank order, after the
-- cursor's (after_rank, after_id) when given.
SELECT d.* FROM deals d
WHERE d.workspace_id = @workspace_id AND d.pipeline_id = @pipeline_id AND d.stage_id = @stage_id
  AND d.status = 'open' AND d.deleted_at IS NULL
  AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id))
  AND (cardinality(@tags::text[]) = 0 OR (SELECT array_agg(lower(t)) FROM unnest(d.tags) AS t) @> @tags::text[])
  AND (sqlc.narg(after_rank)::text IS NULL OR (d.rank, d.id) > (sqlc.narg(after_rank)::text COLLATE "C", sqlc.narg(after_id)::uuid))
ORDER BY d.rank, d.id
LIMIT @row_limit;

-- name: OwnedOpenDeals :many
-- The open deals (not deleted) the owner owns in the lines the reader may see (of one line, when
-- given), the longest untouched first: what Today checks for a missing next activity and rotting.
-- Only what the two flags need: when the deal was touched, its stage's rotting threshold (NULL:
-- never) and whether it has an open activity (not deleted); DealsByIDs reads the deals Today shows.
SELECT d.id, d.touched_at, s.rotting_days,
       EXISTS (SELECT FROM activities a
               WHERE a.workspace_id = d.workspace_id AND a.deal_id = d.id AND a.done_at IS NULL AND a.deleted_at IS NULL)::boolean AS has_open_activity
FROM deals d
JOIN stages s ON s.workspace_id = d.workspace_id AND s.id = d.stage_id
WHERE d.workspace_id = @workspace_id AND d.owner_id = @owner_id AND d.status = 'open' AND d.deleted_at IS NULL
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
ORDER BY d.touched_at, d.id
LIMIT @row_limit;

-- name: DealsByIDs :many
SELECT * FROM deals
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);
