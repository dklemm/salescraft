-- Proposals (docs/SPEC.md §3.12 R-3.12.4, R-3.12.5, §3.13 R-3.13.7; docs/proposals/agents.md §3.1, §3.3):
-- a command an agent's autonomy policy says a person approves first. The command layer writes the row
-- (the propose path) with the one event proposal.create; package server/internal/proposal approves or
-- rejects it. A pending proposal past expires_at reads as expired: nothing runs to expire it.

-- +goose Up

CREATE TABLE proposals (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    agent_id         uuid        NOT NULL,
    -- The proposed command and its input as the agent sent it (decoded and encoded again), run as is
    -- when a person approves it.
    command          text        NOT NULL CHECK (command ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$' AND char_length(command) <= 100),
    input            jsonb       NOT NULL CHECK (jsonb_typeof(input) = 'object'),
    -- The record version the agent read (If-Match), checked again when the proposal is approved.
    expected_version bigint      CHECK (expected_version >= 0),
    rationale        text        NOT NULL DEFAULT '' CHECK (char_length(rationale) <= 2000),
    -- The business lines the input and the records it changes belong to: a reader sees, and a person
    -- decides, only a proposal of lines they may all work in.
    business_lines   uuid[]      NOT NULL CHECK (array_position(business_lines, NULL) IS NULL),
    -- What the command answered when it was proposed, run and rolled back ({result, entities}).
    preview          jsonb       NOT NULL CHECK (jsonb_typeof(preview) = 'object'),
    status           text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    created_at       timestamptz NOT NULL,
    expires_at       timestamptz NOT NULL CHECK (expires_at > created_at),
    decided_by       uuid,
    decided_at       timestamptz,
    reject_reason    text        CHECK (btrim(reject_reason) <> '' AND char_length(reject_reason) <= 1000),
    -- The event of the approved command (its actor the agent, approved_by the person).
    event_id         uuid,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id),
    FOREIGN KEY (workspace_id, event_id) REFERENCES events (workspace_id, id),
    CHECK ((status = 'pending') = (decided_by IS NULL AND decided_at IS NULL)),
    CHECK ((status = 'approved') = (event_id IS NOT NULL)),
    CHECK (status = 'rejected' OR reject_reason IS NULL)
);
-- The queue (proposals.list): the pending proposals oldest first (ListLiveProposals), and those of a
-- status oldest first (ListSettledProposals with a status).
CREATE INDEX proposals_queue ON proposals (workspace_id, status, created_at, id);
-- The proposals decided since a list's walk began, still listed with the pending ones (ListLiveProposals).
CREATE INDEX proposals_decided ON proposals (workspace_id, decided_at) WHERE decided_at IS NOT NULL;
CREATE INDEX proposals_agent ON proposals (workspace_id, agent_id, created_at);
CALL app_enable_tenant_rls('proposals');
GRANT SELECT, INSERT ON proposals TO crm_app;
GRANT UPDATE (status, decided_by, decided_at, reject_reason, event_id) ON proposals TO crm_app;

-- A key whose command became a proposal keeps the proposal as its result: a retry answers it again.
ALTER TABLE idempotency_keys ADD COLUMN proposed boolean NOT NULL DEFAULT false;
