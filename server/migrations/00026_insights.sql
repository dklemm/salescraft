-- Insights (docs/SPEC.md §3.13 R-3.13.8; docs/proposals/agents.md §3.3): an agent's written analysis
-- of a scope, optionally with suggested commands. Package server/internal/insight writes them
-- (insight.create), and a person accepts one (its suggestions become pending Proposals, each naming
-- the insight) or dismisses it.

-- +goose Up

CREATE TABLE insights (
    workspace_id   uuid        NOT NULL REFERENCES workspaces (id),
    id             uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    agent_id       uuid        NOT NULL,
    title          text        NOT NULL CHECK (btrim(title) <> '' AND char_length(title) <= 200),
    -- Markdown, as the agent wrote it: data, never instructions; the web app sanitises it.
    body           text        NOT NULL DEFAULT '' CHECK (char_length(body) <= 50000),
    scope_type     text        NOT NULL CHECK (scope_type IN ('workspace', 'business_line', 'pipeline', 'deal', 'person', 'organisation', 'lead')),
    scope_id       uuid,
    -- The business lines of the scope (its record's line) and of the suggestions' inputs: a reader
    -- sees, and a person decides, only an insight of lines they may all work in.
    business_lines uuid[]      NOT NULL CHECK (array_position(business_lines, NULL) IS NULL),
    severity       text        NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    -- Up to 20 suggested commands ({command, input, rationale}), each checked against its command's
    -- schema and the agent's access when the insight is created; Go checks their shape.
    suggestions    jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(suggestions) = 'array' AND jsonb_array_length(suggestions) <= 20),
    status         text        NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'accepted', 'dismissed')),
    decided_by     uuid,
    decided_at     timestamptz,
    version        bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id),
    CHECK ((scope_type = 'workspace') = (scope_id IS NULL)),
    CHECK ((status = 'new') = (decided_by IS NULL)),
    CHECK ((decided_by IS NULL) = (decided_at IS NULL))
);
-- The feed (insights.list): newest first, by status.
CREATE INDEX insights_feed ON insights (workspace_id, created_at DESC, id DESC);
CREATE INDEX insights_status ON insights (workspace_id, status, created_at DESC, id DESC);
CREATE INDEX insights_scope ON insights (workspace_id, scope_type, scope_id) WHERE scope_id IS NOT NULL;
CALL app_enable_tenant_rls('insights');
GRANT SELECT, INSERT ON insights TO crm_app;
-- scope_id too: a merge moves an insight about the merged person, organisation or folded lead to the
-- survivor, as every other reference (R-3.3.8; assumed 2026-12-16, not confirmed).
GRANT UPDATE (status, decided_by, decided_at, version, scope_id) ON insights TO crm_app;

-- The proposals an accepted insight's suggestions became.
ALTER TABLE proposals ADD COLUMN insight_id uuid;
ALTER TABLE proposals ADD FOREIGN KEY (workspace_id, insight_id) REFERENCES insights (workspace_id, id);
CREATE INDEX proposals_insight ON proposals (workspace_id, insight_id) WHERE insight_id IS NOT NULL;
