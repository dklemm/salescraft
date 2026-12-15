-- PQL rules (docs/SPEC.md R-3.10.8, R-3.10.9; migration 19): package server/internal/pql.

-- name: GetPqlProduct :one
-- The product a rule is for: its line, for the actor's line access, and whether it is archived.
SELECT id, business_line_id, archived_at FROM products
WHERE workspace_id = @workspace_id AND id = @id;

-- name: SharePqlProductRow :one
-- GetPqlProduct, the row held until the transaction ends: pql_rule.create reads it here, so a
-- product.archive (which locks the row) either went first, and create sees it archived, or waits.
SELECT id, business_line_id, archived_at FROM products
WHERE workspace_id = @workspace_id AND id = @id
FOR SHARE;

-- name: LockPqlProduct :exec
-- The product's rules and its leads' PQL flags change one evaluation at a time until the transaction
-- ends: a rule command holds it alone, while ingest.record shares it (SharePqlProduct), so an
-- evaluation never misses a rule or a signal that another transaction is adding meanwhile.
SELECT pg_advisory_xact_lock(hashtextextended('pql:' || sqlc.arg(workspace_id)::uuid::text || ':' || sqlc.arg(product_id)::uuid::text, 0));

-- name: SharePqlProduct :exec
-- ingest.record's side of LockPqlProduct: events of the product go on side by side, never while a
-- rule of it changes.
SELECT pg_advisory_xact_lock_shared(hashtextextended('pql:' || sqlc.arg(workspace_id)::uuid::text || ':' || sqlc.arg(product_id)::uuid::text, 0));

-- name: CreatePqlRule :one
INSERT INTO pql_rules (workspace_id, id, business_line_id, product_id, name, score, conditions, active, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @business_line_id, @product_id, @name, @score, @conditions, @active, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: GetPqlRule :one
SELECT * FROM pql_rules
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockPqlRule :one
-- The rule, locked until the transaction ends: pql_rule.update and pql_rule.delete read it here.
SELECT * FROM pql_rules
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdatePqlRule :one
UPDATE pql_rules
SET name = @name, score = @score, conditions = @conditions, active = @active, version = version + 1, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: DeletePqlRule :one
UPDATE pql_rules SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id AND deleted_at IS NULL
RETURNING *;

-- name: ListPqlRules :many
-- A product's rules, oldest first; the deleted ones only when asked.
SELECT * FROM pql_rules
WHERE workspace_id = @workspace_id AND product_id = @product_id AND (sqlc.arg(deleted)::boolean OR deleted_at IS NULL)
ORDER BY created_at, id;

-- name: ListActivePqlRules :many
-- The rules an evaluation applies: the product's active rules in use, oldest first.
SELECT * FROM pql_rules
WHERE workspace_id = @workspace_id AND product_id = @product_id AND active AND deleted_at IS NULL
ORDER BY created_at, id;

-- name: ListPqlLeads :many
-- The leads a rule change evaluates again: the product's leads in use that are new or qualified, each
-- with its person (an ingest lead always has one) and what its last evaluation said.
SELECT id, person_id, pql_rule_ids, pql_score FROM leads
WHERE workspace_id = @workspace_id AND product_id = @product_id AND deleted_at IS NULL
  AND status IN ('new', 'qualified') AND person_id IS NOT NULL
ORDER BY id;

-- name: ListPqlSignals :many
-- Of these people's signals of the product, those an evaluation of the rules needs, oldest first:
-- for each (person, type, withinDays, count) asked, the newest `count` signals of the type from
-- withinDays days (24-hour periods) before now on (0: ever), and for each (person, type, property) asked, the signal of
-- the type with the highest numeric value of the property, carrying only the properties asked of it.
-- An event condition asks for one signal ever, a count condition for its count in its window, a
-- property condition for its highest value: what pql.Evaluate reads, without the rest of a person's
-- history (docs/SPEC.md R-3.10.9). A signal asked for twice comes once.
WITH wanted AS (
    SELECT w.id, w.person_id, w.type, w.occurred_at, NULL::text AS prop, NULL::jsonb AS val
    FROM unnest(sqlc.arg(person_ids)::uuid[]) AS p (person_id)
    CROSS JOIN (
        SELECT t.type, d.days, n.lim
        FROM unnest(sqlc.arg(window_types)::text[]) WITH ORDINALITY AS t (type, ord)
        JOIN unnest(sqlc.arg(window_days)::int[]) WITH ORDINALITY AS d (days, ord) ON d.ord = t.ord
        JOIN unnest(sqlc.arg(window_counts)::int[]) WITH ORDINALITY AS n (lim, ord) ON n.ord = t.ord
    ) AS c
    CROSS JOIN LATERAL (
        SELECT s.id, s.person_id, s.type, s.occurred_at FROM signals s
        WHERE s.workspace_id = @workspace_id AND s.person_id = p.person_id AND s.product_id = @product_id AND s.type = c.type
          AND s.occurred_at >= CASE WHEN c.days = 0 THEN '-infinity'::timestamptz
                                    ELSE sqlc.arg(now)::timestamptz - make_interval(hours => c.days * 24) END
        ORDER BY s.occurred_at DESC, s.id DESC
        LIMIT c.lim
    ) AS w
    UNION ALL
    SELECT h.id, h.person_id, h.type, h.occurred_at, c.prop, h.val
    FROM unnest(sqlc.arg(person_ids)::uuid[]) AS p (person_id)
    CROSS JOIN (
        SELECT t.type, n.prop
        FROM unnest(sqlc.arg(property_types)::text[]) WITH ORDINALITY AS t (type, ord)
        JOIN unnest(sqlc.arg(property_names)::text[]) WITH ORDINALITY AS n (prop, ord) ON n.ord = t.ord
    ) AS c
    CROSS JOIN LATERAL (
        SELECT s.id, s.person_id, s.type, s.occurred_at, s.properties -> c.prop AS val FROM signals s
        WHERE s.workspace_id = @workspace_id AND s.person_id = p.person_id AND s.product_id = @product_id AND s.type = c.type
          AND jsonb_typeof(s.properties -> c.prop) = 'number'
        ORDER BY (s.properties ->> c.prop)::numeric DESC, s.id
        LIMIT 1
    ) AS h
)
SELECT person_id::uuid AS person_id, type::text AS type, occurred_at::timestamptz AS occurred_at,
       (jsonb_object_agg(prop, val) FILTER (WHERE prop IS NOT NULL))::jsonb AS properties
FROM wanted
GROUP BY id, person_id, type, occurred_at
ORDER BY occurred_at, id;

-- name: SetLeadsPql :execrows
-- What an evaluation says of these leads: the rules they match and the highest of their scores (none:
-- no rule, no score). Neither the lead's version nor its updated_at change: no command edits these
-- fields, so an If-Match the caller read before is still good (docs/SPEC.md R-3.10.9).
UPDATE leads SET pql_rule_ids = @rule_ids, pql_score = sqlc.narg(pql_score)
WHERE workspace_id = @workspace_id AND id = ANY(sqlc.arg(ids)::uuid[]);
