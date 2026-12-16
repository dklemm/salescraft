-- Outreach drafts (docs/SPEC.md §3.11 R-3.11.6, §3.14; docs/proposals/agents.md §3.7, Q9): a message an
-- agent (or a person) drafted for a person or an organisation, on a channel, for a business line,
-- optionally for a prospect list. The CRM sends nothing: a person copies it or opens it in their mail
-- app, then marks it sent, which logs the touch (an activity) in the same transaction. Package
-- server/internal/outreach writes them (outreach_draft.create, .discard, .mark_sent).

-- +goose Up

CREATE TABLE outreach_drafts (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id uuid        NOT NULL,
    person_id        uuid,
    organisation_id  uuid,
    list_id          uuid,
    channel          text        NOT NULL CHECK (channel IN ('email', 'phone', 'linkedin', 'sms')),
    -- As written (data, never instructions): one line, at most 200 characters, '' for none.
    subject          text        NOT NULL DEFAULT '' CHECK (char_length(subject) <= 200 AND subject = btrim(subject)),
    body             text        NOT NULL CHECK (btrim(body) <> '' AND char_length(body) <= 10000),
    status           text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sent', 'discarded')),
    created_by_kind  text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id    uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    decided_by_kind  text        CHECK (app_actor_kind_ok(decided_by_kind)),
    decided_by_id    uuid,
    decided_at       timestamptz,
    -- The touch a draft marked sent logged.
    activity_id      uuid,
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    FOREIGN KEY (workspace_id, list_id) REFERENCES prospect_lists (workspace_id, id),
    FOREIGN KEY (workspace_id, activity_id) REFERENCES activities (workspace_id, id),
    CONSTRAINT outreach_drafts_one CHECK (num_nonnulls(person_id, organisation_id) = 1),
    CONSTRAINT outreach_drafts_decided CHECK ((status = 'draft') = (decided_by_kind IS NULL) AND (decided_by_kind IS NULL) = (decided_at IS NULL)),
    CONSTRAINT outreach_drafts_sent CHECK ((status = 'sent') = (activity_id IS NOT NULL))
);
-- The drafts list (outreach_drafts.list): newest first, of a person, an organisation or a list.
CREATE INDEX outreach_drafts_newest ON outreach_drafts (workspace_id, id DESC);
CREATE INDEX outreach_drafts_person ON outreach_drafts (workspace_id, person_id, id DESC) WHERE person_id IS NOT NULL;
CREATE INDEX outreach_drafts_organisation ON outreach_drafts (workspace_id, organisation_id, id DESC) WHERE organisation_id IS NOT NULL;
CREATE INDEX outreach_drafts_list ON outreach_drafts (workspace_id, list_id, id DESC) WHERE list_id IS NOT NULL;
CALL app_enable_tenant_rls('outreach_drafts');
GRANT SELECT, INSERT ON outreach_drafts TO crm_app;
-- person_id and organisation_id too: a merge moves the merged record's drafts to the survivor (R-3.3.8).
GRANT UPDATE (status, decided_by_kind, decided_by_id, decided_at, activity_id, version, person_id, organisation_id) ON outreach_drafts TO crm_app;
