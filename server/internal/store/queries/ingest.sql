-- Ingest keys (docs/SPEC.md §3.10): package server/internal/ingest.

-- name: CreateIngestKey :one
INSERT INTO ingest_keys (workspace_id, id, product_id, name, salt, secret_hint, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @product_id, @name, @salt, @secret_hint, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: CountLiveIngestKeys :one
-- The product's keys that are not revoked. The caller holds the product's lock (LockProduct), so two
-- keys created at once never both pass the limit.
SELECT count(*) FROM ingest_keys
WHERE workspace_id = @workspace_id AND product_id = @product_id AND revoked_at IS NULL;

-- name: LockIngestKey :one
-- The key, locked until the transaction ends, with its product's business line.
SELECT k.id, k.product_id, k.revoked_at, p.business_line_id
FROM ingest_keys k
JOIN products p ON p.workspace_id = k.workspace_id AND p.id = k.product_id
WHERE k.workspace_id = @workspace_id AND k.id = @id
FOR NO KEY UPDATE OF k;

-- name: GetIngestProduct :one
-- The product whose ingest keys are listed: its business line, for the reader's line access.
SELECT id, business_line_id FROM products
WHERE workspace_id = @workspace_id AND id = @id;

-- name: RevokeIngestKey :one
UPDATE ingest_keys SET revoked_at = coalesce(revoked_at, now())
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListIngestKeys :many
-- The product's keys, revoked ones too, newest first.
SELECT * FROM ingest_keys
WHERE workspace_id = @workspace_id AND product_id = @product_id
ORDER BY created_at DESC, id DESC;

-- name: GetIngestKeyForRequest :one
-- The key a signed request names, with its product's business line: what the ingest endpoint needs to
-- verify the request and to act as the key.
SELECT k.id, k.product_id, k.salt, k.revoked_at, k.last_used_at, p.business_line_id
FROM ingest_keys k
JOIN products p ON p.workspace_id = k.workspace_id AND p.id = k.product_id
WHERE k.workspace_id = @workspace_id AND k.id = @id;

-- name: TouchIngestKey :exec
-- Records that the key signed a request now, unless it was recorded since stale_before (at most once
-- per interval).
UPDATE ingest_keys SET last_used_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id
  AND (last_used_at IS NULL OR last_used_at <= @stale_before::timestamptz);

-- Product users and signals (docs/SPEC.md R-3.10.6): ingest.record.

-- name: GetRecordProduct :one
-- The product an event is recorded for: its line and its name (a new lead's title).
SELECT id, business_line_id, name FROM products
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockProductUser :exec
-- Serialises the events of one product user until the transaction ends, so two at once find the
-- person, the lead and the event the first records instead of creating them twice.
SELECT pg_advisory_xact_lock(hashtextextended('ingest:' || sqlc.arg(workspace_id)::uuid::text || ':' || sqlc.arg(product_id)::uuid::text || ':' || sqlc.arg(external_user_id)::text, 0));

-- name: SignalExists :one
-- Whether the product sent an event with this id before.
SELECT EXISTS (
    SELECT FROM signals
    WHERE workspace_id = @workspace_id AND product_id = @product_id AND external_event_id = @external_event_id);

-- name: GetProductUser :one
SELECT * FROM product_users
WHERE workspace_id = @workspace_id AND product_id = @product_id AND external_user_id = @external_user_id;

-- name: CreateProductUser :one
INSERT INTO product_users (workspace_id, id, product_id, external_user_id, person_id)
VALUES (@workspace_id, @id, @product_id, @external_user_id, @person_id)
RETURNING *;

-- name: SetProductUserPerson :exec
-- The product user is the survivor of a merge of the person they were.
UPDATE product_users SET person_id = @person_id
WHERE workspace_id = @workspace_id AND id = @id;

-- name: FindPersonOrganisationByName :one
-- An organisation (not deleted) the person works for with this name, in any case: the organisation of
-- an event that names one without a domain.
SELECT o.id FROM person_organisations po
JOIN organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id
WHERE po.workspace_id = @workspace_id AND po.person_id = @person_id AND o.deleted_at IS NULL
  AND lower(o.name) = lower(@name)
ORDER BY po.is_primary DESC, po.created_at, o.id
LIMIT 1;

-- name: FindProductLead :one
-- The person's lead in use for the product, whatever its status (one at most: leads_person_product),
-- locked.
SELECT * FROM leads
WHERE workspace_id = @workspace_id AND person_id = @person_id AND product_id = @product_id AND deleted_at IS NULL
FOR NO KEY UPDATE;

-- name: CreateIngestLead :one
-- A lead product ingest opens: of the product, source ingest.
INSERT INTO leads (
    workspace_id, id, business_line_id, title, source, person_id, organisation_id, product_id,
    attribution, tags, custom, created_by_kind, created_by_id)
VALUES (
    @workspace_id, @id, @business_line_id, @title, 'ingest', @person_id, sqlc.narg(organisation_id), @product_id,
    '{}', '{}', '{}', @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: SetLeadOrganisation :one
-- Gives a lead without an organisation the one an event names.
UPDATE leads SET organisation_id = @organisation_id, version = version + 1, updated_at = now()
WHERE workspace_id = @workspace_id AND id = @id AND organisation_id IS NULL
RETURNING *;

-- name: InsertSignal :one
INSERT INTO signals (
    workspace_id, id, product_id, person_id, lead_id, type, external_event_id, properties, occurred_at, ingest_key_id)
VALUES (
    @workspace_id, @id, @product_id, @person_id, @lead_id, @type, @external_event_id, @properties, @occurred_at,
    @ingest_key_id)
RETURNING *;

-- name: ListLeadSignals :many
-- The lead's signals, newest first (by when they happened), at most limit_count.
SELECT * FROM signals
WHERE workspace_id = @workspace_id AND lead_id = @lead_id
ORDER BY occurred_at DESC, id DESC
LIMIT @limit_count;
