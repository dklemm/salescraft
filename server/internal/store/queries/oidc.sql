-- name: GetOIDCProvider :one
SELECT * FROM oidc_providers
WHERE workspace_id = @workspace_id;

-- name: LockOIDCProvider :one
-- The provider, locked until the transaction ends: oidc_provider.set and .remove read its version here.
SELECT * FROM oidc_providers
WHERE workspace_id = @workspace_id
FOR UPDATE;

-- name: InsertOIDCProvider :one
INSERT INTO oidc_providers (workspace_id, display_name, issuer, client_id, client_secret_sealed, allowed_domains,
                            newcomer_all_lines, newcomer_lines)
VALUES (@workspace_id, @display_name, @issuer, @client_id, sqlc.narg(client_secret_sealed), @allowed_domains::text[],
        @newcomer_all_lines, @newcomer_lines::uuid[])
RETURNING *;

-- name: UpdateOIDCProvider :one
UPDATE oidc_providers
SET display_name = @display_name, issuer = @issuer, client_id = @client_id,
    client_secret_sealed = sqlc.narg(client_secret_sealed), allowed_domains = @allowed_domains::text[],
    newcomer_all_lines = @newcomer_all_lines, newcomer_lines = @newcomer_lines::uuid[], version = version + 1
WHERE workspace_id = @workspace_id
RETURNING *;

-- name: DeleteOIDCProvider :exec
DELETE FROM oidc_providers
WHERE workspace_id = @workspace_id;

-- name: GetSignInMethods :one
-- What the sign-in page offers: the workspace's mode, and its provider's name if it has one.
SELECT w.sign_in_mode, p.display_name AS oidc_display_name
FROM workspaces w
LEFT JOIN oidc_providers p ON p.workspace_id = w.id
WHERE w.id = @workspace_id;
