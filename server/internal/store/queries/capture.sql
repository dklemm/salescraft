-- Capture tokens and capture.submit (docs/SPEC.md §3.9): package server/internal/capture.

-- name: CreateCaptureToken :one
INSERT INTO capture_tokens (workspace_id, id, business_line_id, name, allow_deals, token_hash, token_hint, created_by_kind,
                            created_by_id, expires_at)
VALUES (@workspace_id, @id, @business_line_id, @name, @allow_deals, @token_hash, @token_hint, @created_by_kind,
        sqlc.narg(created_by_id), sqlc.narg(expires_at))
RETURNING *;

-- name: LockCaptureToken :one
-- The token, locked until the transaction ends: what revoking and renaming it read.
SELECT * FROM capture_tokens
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: GetCaptureToken :one
SELECT * FROM capture_tokens
WHERE workspace_id = @workspace_id AND id = @id;

-- name: RevokeCaptureToken :one
UPDATE capture_tokens SET revoked_at = coalesce(revoked_at, now())
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: RenameCaptureToken :one
UPDATE capture_tokens SET name = @name
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListCaptureTokens :many
-- The workspace's tokens, revoked and expired ones too, newest first; of one line when business_line_id
-- is given.
SELECT * FROM capture_tokens
WHERE workspace_id = @workspace_id
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR business_line_id = sqlc.narg(business_line_id)::uuid)
ORDER BY created_at DESC, id DESC;

-- name: GetCaptureTokenByHash :one
-- The token a bearer request presents, by the SHA-256 of its text, in the request's workspace.
SELECT id, business_line_id, expires_at, revoked_at, last_used_at FROM capture_tokens
WHERE workspace_id = @workspace_id AND token_hash = @token_hash;

-- name: TouchCaptureToken :exec
-- Records that the token was used now, unless it was recorded since stale_before (at most once per
-- interval).
UPDATE capture_tokens SET last_used_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id
  AND (last_used_at IS NULL OR last_used_at <= @stale_before::timestamptz);

-- name: FindMemberByEmail :one
-- The user id of the workspace's member with this email address (any case): a capture's owner.
SELECT m.user_id FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.workspace_id = @workspace_id AND u.email = lower(@email);

-- name: LockCaptureKey :exec
-- Serialises the captures of one person (or organisation) into one line until the transaction ends,
-- so two at once find each other's lead instead of opening two.
SELECT pg_advisory_xact_lock(hashtextextended('capture:' || sqlc.arg(workspace_id)::uuid::text || ':' || sqlc.arg(key)::text, 0));

-- name: FindOpenLeadOfPerson :one
-- The person's newest open lead (new or qualified, not deleted) in the line, locked.
SELECT * FROM leads
WHERE workspace_id = @workspace_id AND business_line_id = @business_line_id AND person_id = @person_id
  AND status IN ('new', 'qualified') AND deleted_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT 1
FOR NO KEY UPDATE;

-- name: FindOpenLeadOfOrganisation :one
-- The organisation's newest open lead without a person in the line, locked.
SELECT * FROM leads
WHERE workspace_id = @workspace_id AND business_line_id = @business_line_id AND organisation_id = @organisation_id
  AND person_id IS NULL AND status IN ('new', 'qualified') AND deleted_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT 1
FOR NO KEY UPDATE;

-- name: CreateCapturedLead :one
-- A lead capture.submit opens: with its source, attribution and consent.
INSERT INTO leads (
    workspace_id, id, business_line_id, title, source, target_pipeline_id, person_id, organisation_id, owner_id,
    attribution, consent, tags, custom, created_by_kind, created_by_id)
VALUES (
    @workspace_id, @id, @business_line_id, @title, @source, sqlc.narg(target_pipeline_id), sqlc.narg(person_id),
    sqlc.narg(organisation_id), sqlc.narg(owner_id), @attribution, sqlc.narg(consent), @tags, @custom, @created_by_kind,
    sqlc.narg(created_by_id))
RETURNING *;
