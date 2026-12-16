-- OAuth 2.1 for MCP clients (docs/SPEC.md R-3.13.12 to R-3.13.16): package server/internal/oauth.

-- name: CreateOAuthClient :one
INSERT INTO oauth_clients (workspace_id, id, client_name, redirect_uris)
VALUES (@workspace_id, @id, @client_name, @redirect_uris)
RETURNING *;

-- name: GetOAuthClient :one
SELECT * FROM oauth_clients
WHERE workspace_id = @workspace_id AND id = @id;

-- name: DeleteUnusedOAuthClients :exec
-- The clients that registered before the time and were never used: what a registration clears.
DELETE FROM oauth_clients
WHERE workspace_id = @workspace_id AND last_used_at IS NULL AND created_at < @before;

-- name: TouchOAuthClient :exec
UPDATE oauth_clients SET last_used_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id;

-- name: CreateOAuthRequest :one
INSERT INTO oauth_requests (workspace_id, id, client_id, client_kind, client_name, redirect_uri, scopes, state, code_challenge, resource, created_at, expires_at)
VALUES (@workspace_id, @id, @client_id, @client_kind, @client_name, @redirect_uri, @scopes, sqlc.narg(state), @code_challenge, @resource, @created_at, @expires_at)
RETURNING *;

-- name: DeleteStaleOAuthRequests :exec
-- The requests that expired before the time: what a new request clears.
DELETE FROM oauth_requests
WHERE workspace_id = @workspace_id AND expires_at < @before;

-- name: GetOAuthRequest :one
SELECT * FROM oauth_requests
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockOAuthRequest :one
-- The request, locked until the transaction ends: deciding it reads and marks it here.
SELECT * FROM oauth_requests
WHERE workspace_id = @workspace_id AND id = @id
FOR UPDATE;

-- name: DecideOAuthRequest :exec
UPDATE oauth_requests SET decided_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id;

-- name: CreateOAuthGrant :one
INSERT INTO oauth_grants (workspace_id, id, agent_id, client_id, client_kind, client_name, redirect_uri, scopes, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @agent_id, @client_id, @client_kind, @client_name, @redirect_uri, @scopes, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: LockOAuthGrant :one
-- The grant, locked until the transaction ends: issuing, rotating and revoking its tokens read it here.
SELECT * FROM oauth_grants
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: RevokeOAuthGrant :exec
-- Revokes the grant and every token of it that has not expired (an expired one authenticates nothing
-- already); revoking a revoked grant changes nothing.
WITH grant_row AS (
    UPDATE oauth_grants SET revoked_at = @now::timestamptz
    WHERE oauth_grants.workspace_id = @workspace_id AND oauth_grants.id = @id AND oauth_grants.revoked_at IS NULL
    RETURNING oauth_grants.workspace_id, oauth_grants.id
)
UPDATE oauth_tokens SET revoked_at = @now::timestamptz
FROM grant_row
WHERE oauth_tokens.workspace_id = grant_row.workspace_id AND oauth_tokens.grant_id = grant_row.id
  AND oauth_tokens.revoked_at IS NULL AND oauth_tokens.expires_at > @now::timestamptz;

-- name: ListOAuthGrants :many
-- An agent's connected clients, revoked ones too, newest first.
SELECT * FROM oauth_grants
WHERE workspace_id = @workspace_id AND agent_id = @agent_id
ORDER BY created_at DESC, id DESC;

-- name: TouchOAuthGrant :exec
-- Records the grant's use, unless it was recorded since stale_before.
UPDATE oauth_grants SET last_used_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id
  AND (last_used_at IS NULL OR last_used_at < @stale_before::timestamptz);

-- name: CreateOAuthCode :exec
INSERT INTO oauth_codes (workspace_id, id, grant_id, code_hash, code_challenge, redirect_uri, resource, created_at, expires_at)
VALUES (@workspace_id, @id, @grant_id, @code_hash, @code_challenge, @redirect_uri, @resource, @created_at, @expires_at);

-- name: GetOAuthCodeByHash :one
-- The code and its grant's agent: whom exchanging it runs as.
SELECT c.grant_id, g.agent_id, g.client_id
FROM oauth_codes c
JOIN oauth_grants g ON g.workspace_id = c.workspace_id AND g.id = c.grant_id
WHERE c.workspace_id = @workspace_id AND c.code_hash = @code_hash;

-- name: LockOAuthCodeByHash :one
SELECT * FROM oauth_codes
WHERE workspace_id = @workspace_id AND code_hash = @code_hash
FOR UPDATE;

-- name: UseOAuthCode :exec
UPDATE oauth_codes SET used_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id;

-- name: DeleteExpiredOAuthCodes :exec
-- The grant's codes that expired before the time: what issuing tokens for it clears.
DELETE FROM oauth_codes
WHERE workspace_id = @workspace_id AND grant_id = @grant_id AND expires_at < @before::timestamptz;

-- name: CreateOAuthToken :exec
INSERT INTO oauth_tokens (workspace_id, id, grant_id, kind, token_hash, resource, scopes, created_at, expires_at)
VALUES (@workspace_id, @id, @grant_id, @kind, @token_hash, @resource, @scopes, @created_at, @expires_at);

-- name: DeleteExpiredOAuthTokens :exec
-- The grant's tokens that expired before the time: what issuing tokens for it clears. An expired
-- token authenticates nothing and refreshes nothing.
DELETE FROM oauth_tokens
WHERE workspace_id = @workspace_id AND grant_id = @grant_id AND expires_at < @before::timestamptz;

-- name: GetOAuthTokenGrant :one
-- The grant of a token, read without a lock: a refresh locks the grant first, then the token, in the
-- order revoking does.
SELECT grant_id FROM oauth_tokens
WHERE workspace_id = @workspace_id AND token_hash = @token_hash;

-- name: LockOAuthTokenByHash :one
-- A token with its grant's client and state, locked until the transaction ends: rotating a refresh
-- token and revoking read it here. Lock the token's grant first (LockOAuthGrant), as revoking does.
SELECT t.id, t.grant_id, t.kind, t.resource, t.scopes AS token_scopes, t.expires_at, t.used_at, t.revoked_at,
       g.client_id, g.scopes, g.agent_id, g.revoked_at AS grant_revoked_at
FROM oauth_tokens t
JOIN oauth_grants g ON g.workspace_id = t.workspace_id AND g.id = t.grant_id
WHERE t.workspace_id = @workspace_id AND t.token_hash = @token_hash
FOR UPDATE OF t;

-- name: UseOAuthToken :exec
UPDATE oauth_tokens SET used_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetOAuthAccessToken :one
-- An access token with what authenticating it needs: its scopes, its grant's scopes and state, and its
-- agent.
SELECT t.grant_id, t.resource, t.expires_at, t.revoked_at, t.scopes AS token_scopes,
       g.scopes, g.revoked_at AS grant_revoked_at, g.last_used_at AS grant_last_used_at,
       a.id AS agent_id, a.name AS agent_name, a.all_lines AS agent_all_lines, a.status AS agent_status
FROM oauth_tokens t
JOIN oauth_grants g ON g.workspace_id = t.workspace_id AND g.id = t.grant_id
JOIN agents a ON a.workspace_id = g.workspace_id AND a.id = g.agent_id
WHERE t.workspace_id = @workspace_id AND t.token_hash = @token_hash AND t.kind = 'access';
