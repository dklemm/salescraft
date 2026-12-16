-- Agents, their line access, policies and API tokens (docs/SPEC.md §3.13): package server/internal/agent.

-- name: CreateAgent :one
INSERT INTO agents (workspace_id, id, name, description, all_lines, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @name, @description, @all_lines, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: LockAgent :one
-- The agent, locked until the transaction ends: a command that changes it, its policy or its tokens
-- reads its version and status here.
SELECT * FROM agents
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: GetAgent :one
SELECT * FROM agents
WHERE workspace_id = @workspace_id AND id = @id;

-- name: ListAgents :many
-- The workspace's agents, by name whatever its case.
SELECT * FROM agents
WHERE workspace_id = @workspace_id
ORDER BY lower(name), id;

-- name: UpdateAgent :one
UPDATE agents SET name = @name, description = @description, all_lines = @all_lines, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetAgentStatus :one
UPDATE agents SET status = @status, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: BumpAgentVersion :one
-- A change of the agent's policy is a change of the agent: its version moves.
UPDATE agents SET version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: DeleteAgentLines :exec
DELETE FROM agent_lines
WHERE workspace_id = @workspace_id AND agent_id = @agent_id;

-- name: InsertAgentLines :exec
INSERT INTO agent_lines (workspace_id, agent_id, business_line_id)
SELECT @workspace_id, @agent_id, unnest(@lines::uuid[]);

-- name: ListAgentLines :many
-- The chosen lines of the workspace's agents (of one, when agent_id is given).
SELECT agent_id, business_line_id FROM agent_lines
WHERE workspace_id = @workspace_id AND (sqlc.narg(agent_id)::uuid IS NULL OR agent_id = sqlc.narg(agent_id))
ORDER BY agent_id, business_line_id;

-- name: UpsertAgentPolicy :exec
INSERT INTO agent_policies (workspace_id, agent_id, command, policy)
VALUES (@workspace_id, @agent_id, @command, @policy)
ON CONFLICT (workspace_id, agent_id, command) DO UPDATE SET policy = excluded.policy;

-- name: DeleteAgentPolicy :exec
DELETE FROM agent_policies
WHERE workspace_id = @workspace_id AND agent_id = @agent_id AND command = @command;

-- name: ListAgentPolicies :many
-- An agent's overrides, by name.
SELECT command, policy FROM agent_policies
WHERE workspace_id = @workspace_id AND agent_id = @agent_id
ORDER BY command;

-- name: CreateAgentToken :one
INSERT INTO agent_tokens (workspace_id, id, agent_id, name, scopes, token_hash, token_hint, created_by_kind, created_by_id, expires_at)
VALUES (@workspace_id, @id, @agent_id, @name, @scopes, @token_hash, @token_hint, @created_by_kind, sqlc.narg(created_by_id), @expires_at)
RETURNING *;

-- name: LockAgentToken :one
-- The token, locked until the transaction ends: what revoking it reads.
SELECT * FROM agent_tokens
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: RevokeAgentToken :one
UPDATE agent_tokens SET revoked_at = coalesce(revoked_at, now())
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListAgentTokens :many
-- An agent's tokens, revoked and expired ones too, newest first.
SELECT * FROM agent_tokens
WHERE workspace_id = @workspace_id AND agent_id = @agent_id
ORDER BY created_at DESC, id DESC;

-- name: GetAgentTokenByHash :one
-- The token a bearer request presents, by the SHA-256 of its text, in the request's workspace, with
-- its agent.
SELECT t.id, t.agent_id, t.scopes, t.expires_at, t.revoked_at, t.last_used_at, a.name AS agent_name, a.status AS agent_status,
       a.all_lines AS agent_all_lines
FROM agent_tokens t
JOIN agents a ON a.workspace_id = t.workspace_id AND a.id = t.agent_id
WHERE t.workspace_id = @workspace_id AND t.token_hash = @token_hash;

-- name: TouchAgentToken :exec
-- Records that the token was used now, unless it was recorded since stale_before (at most once per
-- interval).
UPDATE agent_tokens SET last_used_at = @now::timestamptz
WHERE workspace_id = @workspace_id AND id = @id
  AND (last_used_at IS NULL OR last_used_at <= @stale_before::timestamptz);
