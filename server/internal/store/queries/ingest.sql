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
