-- Proposals (docs/SPEC.md §3.12 R-3.12.4, R-3.12.5, §3.13 R-3.13.7): the command layer inserts them
-- (the propose path); package server/internal/proposal decides and reads them. A pending proposal past
-- expires_at reads as expired (the lists rank them at their walk's instant, @at). The lists never read an
-- input, which takes up to a command's body limit: each row has the input's size and summary instead
-- (input_bytes, input_summary: migration 30), so its columns are named, every one but input.

-- name: InsertProposal :exec
-- insight_id: the accepted insight whose suggestion it is (agents/06), NULL for an agent's own proposal.
INSERT INTO proposals (workspace_id, id, agent_id, command, input, expected_version, rationale, business_lines, preview, created_at, expires_at, insight_id)
VALUES (@workspace_id, @id, @agent_id, @command, @input, sqlc.narg(expected_version), @rationale, @business_lines::uuid[], @preview, @created_at, @expires_at, sqlc.narg(insight_id));

-- name: GetProposal :one
-- The proposal with its agent's name.
SELECT sqlc.embed(proposals), agents.name AS agent_name
FROM proposals
JOIN agents ON agents.workspace_id = proposals.workspace_id AND agents.id = proposals.agent_id
WHERE proposals.workspace_id = @workspace_id AND proposals.id = @id;

-- name: LockProposal :one
-- The proposal, locked until the transaction ends: what approving or rejecting it reads, so of two
-- people deciding at once the second sees the first's decision.
SELECT * FROM proposals
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: ApproveProposal :exec
UPDATE proposals SET status = 'approved', decided_by = @decided_by, decided_at = @decided_at, event_id = @event_id
WHERE workspace_id = @workspace_id AND id = @id AND status = 'pending';

-- name: RejectProposal :exec
UPDATE proposals SET status = 'rejected', decided_by = @decided_by, decided_at = @decided_at, reject_reason = sqlc.narg(reject_reason)
WHERE workspace_id = @workspace_id AND id = @id AND status = 'pending';

-- name: ListLiveProposals :many
-- The proposals that were pending and not expired at @at (a list's instant: the first page's, so every
-- page of one walk ranks against it) of lines the reader may all work in (all_lines: any), oldest
-- first, after the cursor. Those still pending are read through proposals_queue; those decided since
-- @at through proposals_decided (a status=pending walk lists them too: they were pending at @at).
SELECT proposals.workspace_id, proposals.id, proposals.agent_id, proposals.command, proposals.input_bytes, proposals.input_summary,
       proposals.expected_version, proposals.rationale, proposals.business_lines, proposals.preview, proposals.status,
       proposals.created_at, proposals.expires_at, proposals.decided_by, proposals.decided_at, proposals.reject_reason,
       proposals.event_id, proposals.insight_id, agents.name AS agent_name
FROM proposals
JOIN agents ON agents.workspace_id = proposals.workspace_id AND agents.id = proposals.agent_id
WHERE proposals.workspace_id = @workspace_id AND proposals.status = 'pending' AND proposals.expires_at > @at::timestamptz
  AND (@all_lines::boolean OR proposals.business_lines <@ @lines::uuid[])
  AND (sqlc.narg(agent_id)::uuid IS NULL OR proposals.agent_id = sqlc.narg(agent_id)::uuid)
  AND (sqlc.narg(line)::uuid IS NULL OR sqlc.narg(line)::uuid = ANY (proposals.business_lines))
  AND (sqlc.narg(command)::text IS NULL OR proposals.command = sqlc.narg(command)::text)
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL OR
       (proposals.created_at, proposals.id) > (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
UNION ALL
SELECT proposals.workspace_id, proposals.id, proposals.agent_id, proposals.command, proposals.input_bytes, proposals.input_summary,
       proposals.expected_version, proposals.rationale, proposals.business_lines, proposals.preview, proposals.status,
       proposals.created_at, proposals.expires_at, proposals.decided_by, proposals.decided_at, proposals.reject_reason,
       proposals.event_id, proposals.insight_id, agents.name AS agent_name
FROM proposals
JOIN agents ON agents.workspace_id = proposals.workspace_id AND agents.id = proposals.agent_id
WHERE proposals.workspace_id = @workspace_id
  AND proposals.decided_at > @at::timestamptz AND proposals.expires_at > @at::timestamptz
  AND (@all_lines::boolean OR proposals.business_lines <@ @lines::uuid[])
  AND (sqlc.narg(agent_id)::uuid IS NULL OR proposals.agent_id = sqlc.narg(agent_id)::uuid)
  AND (sqlc.narg(line)::uuid IS NULL OR sqlc.narg(line)::uuid = ANY (proposals.business_lines))
  AND (sqlc.narg(command)::text IS NULL OR proposals.command = sqlc.narg(command)::text)
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL OR
       (proposals.created_at, proposals.id) > (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at, id
LIMIT @max_rows;

-- name: ListSettledProposals :many
-- The rest at @at: the proposals decided or expired by then, of lines the reader may all work in, with
-- the stored status (status: 'pending' for the expired ones), oldest first, after the cursor; with a
-- status, read through proposals_queue.
SELECT proposals.workspace_id, proposals.id, proposals.agent_id, proposals.command, proposals.input_bytes, proposals.input_summary,
       proposals.expected_version, proposals.rationale, proposals.business_lines, proposals.preview, proposals.status,
       proposals.created_at, proposals.expires_at, proposals.decided_by, proposals.decided_at, proposals.reject_reason,
       proposals.event_id, proposals.insight_id, agents.name AS agent_name
FROM proposals
JOIN agents ON agents.workspace_id = proposals.workspace_id AND agents.id = proposals.agent_id
WHERE proposals.workspace_id = @workspace_id
  AND (proposals.expires_at <= @at::timestamptz OR proposals.decided_at <= @at::timestamptz)
  AND (sqlc.narg(status)::text IS NULL OR proposals.status = sqlc.narg(status)::text)
  AND (@all_lines::boolean OR proposals.business_lines <@ @lines::uuid[])
  AND (sqlc.narg(agent_id)::uuid IS NULL OR proposals.agent_id = sqlc.narg(agent_id)::uuid)
  AND (sqlc.narg(line)::uuid IS NULL OR sqlc.narg(line)::uuid = ANY (proposals.business_lines))
  AND (sqlc.narg(command)::text IS NULL OR proposals.command = sqlc.narg(command)::text)
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL OR
       (proposals.created_at, proposals.id) > (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY proposals.created_at, proposals.id
LIMIT @max_rows;

-- name: GetProposalAgent :one
-- The agent a proposal runs as when approved: its status, name and line access as they are now.
SELECT agents.id, agents.name, agents.status, agents.all_lines,
       coalesce((SELECT array_agg(business_line_id ORDER BY business_line_id) FROM agent_lines
                 WHERE agent_lines.workspace_id = agents.workspace_id AND agent_lines.agent_id = agents.id), '{}')::uuid[] AS lines
FROM agents
WHERE agents.workspace_id = @workspace_id AND agents.id = @id;
