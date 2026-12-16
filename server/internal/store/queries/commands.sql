-- The command layer's queries (server/internal/command). Only the command layer calls these: handlers
-- never write events (a test in the command package enforces it).

-- name: InsertEvent :exec
-- occurred_at is the command layer's time for a dated run (demo data), else NULL: the transaction's
-- start (now()), as the other timestamps the run writes.
INSERT INTO events (workspace_id, id, actor_kind, actor_id, approved_by, command, arguments, entities, result, occurred_at)
VALUES (@workspace_id, @id, @actor_kind, @actor_id, sqlc.narg(approved_by), @command, @arguments, @entities, @result,
        coalesce(sqlc.narg(occurred_at)::timestamptz, now()));

-- name: InsertEventOutreachOverride :exec
-- The outreach override the event's command ran on: the person's reason and the rules it lifted.
INSERT INTO event_outreach_overrides (workspace_id, event_id, reason, rules)
VALUES (@workspace_id, @event_id, @reason, @rules::text[]);

-- name: InsertEventLines :exec
-- The business lines of the event's entities, each once.
INSERT INTO event_lines (workspace_id, event_id, business_line_id)
SELECT DISTINCT @workspace_id::uuid, @event_id::uuid, unnest(@lines::uuid[]);

-- name: GetIdempotencyKey :one
SELECT command, request_hash, event_id, result, entities, proposed
FROM idempotency_keys
WHERE workspace_id = @workspace_id AND actor_kind = @actor_kind AND actor_id = @actor_id AND key = @key
  AND expires_at > @now;

-- name: DeleteExpiredIdempotencyKeys :exec
DELETE FROM idempotency_keys WHERE workspace_id = @workspace_id AND expires_at <= @now;

-- name: InsertIdempotencyKey :execrows
-- Nothing is inserted when a concurrent command with the same key committed first. proposed: the
-- command became a proposal, which result holds.
INSERT INTO idempotency_keys
    (workspace_id, actor_kind, actor_id, key, command, request_hash, event_id, result, entities, created_at, expires_at, proposed)
VALUES (@workspace_id, @actor_kind, @actor_id, @key, @command, @request_hash, @event_id, @result, @entities, @created_at, @expires_at, @proposed)
ON CONFLICT DO NOTHING;
