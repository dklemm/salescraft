-- Outreach overrides in the event log (docs/SPEC.md §3.12, §3.14; docs/proposals/agents.md §3.1): when a
-- person runs an outreach command the outreach rules deny, giving a written reason, the command's event
-- records the reason and the rules it overrode, so the audit trail shows it without reading the
-- command's arguments. One row per such event, written by the command layer in the command's
-- transaction from what its in-transaction checks recorded; append-only like the events themselves.
-- Beside events rather than a column of it, like event_lines: most events have none
-- (docs/decisions/2026-12-16-outreach-overrides-recorded-beside-the-event-in-event-outrea.md).

-- +goose Up

CREATE TABLE event_outreach_overrides (
    workspace_id uuid   NOT NULL REFERENCES workspaces (id),
    event_id     uuid   NOT NULL,
    -- The person's reason, as command.OutreachOverride validated it.
    reason       text   NOT NULL CHECK (btrim(reason) <> '' AND char_length(reason) <= 1000),
    -- The keys of the rules the override lifted (e.g. DACH-cold-email), each once, at least one.
    rules        text[] NOT NULL CHECK (
        cardinality(rules) >= 1 AND array_position(rules, NULL) IS NULL AND NOT ('' = ANY (rules))
    ),
    PRIMARY KEY (workspace_id, event_id),
    FOREIGN KEY (workspace_id, event_id) REFERENCES events (workspace_id, id)
);
CALL app_enable_tenant_rls('event_outreach_overrides');
GRANT SELECT, INSERT ON event_outreach_overrides TO crm_app;
