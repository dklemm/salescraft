-- ProspectLists and logged touches (docs/SPEC.md §3.11; docs/proposals/inbound.md §3 "ProspectLists and
-- logged touches"). A prospect list is a named list of people and organisations of one business line,
-- worked on one channel, with a status per member. A logged touch is an activity (00009) of the
-- channel's type, done, with the direction outbound; the touch's line is in its event.

-- +goose Up

-- What an activity was, seen from the team: an outbound touch (touch.log) or, later, an inbound one.
-- Absent for activities that are neither (a task, a meeting planned).
ALTER TABLE activities ADD COLUMN direction text CHECK (direction IN ('outbound', 'inbound'));

-- A prospect list: its name unique in its line whatever its case, archived lists included (so
-- unarchiving one never clashes). Archived lists stay for the records that name them; a list is never
-- deleted.
CREATE TABLE prospect_lists (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id uuid        NOT NULL,
    name             text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    description      text        NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    channel          text        NOT NULL CHECK (channel IN ('email', 'phone', 'linkedin', 'sms')),
    owner_id         uuid,
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_by_kind  text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id    uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    archived_at      timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id),
    FOREIGN KEY (workspace_id, owner_id) REFERENCES memberships (workspace_id, user_id) ON DELETE SET NULL (owner_id)
);
CREATE UNIQUE INDEX prospect_lists_name ON prospect_lists (workspace_id, business_line_id, lower(name));
CREATE INDEX prospect_lists_owner ON prospect_lists (workspace_id, owner_id);
CALL app_enable_tenant_rls('prospect_lists');
GRANT SELECT, INSERT, UPDATE ON prospect_lists TO crm_app;

-- A member of a list: a person or an organisation (exactly one), once per list. An excluded member
-- has the reason it was excluded, and only an excluded one. Removing a member deletes its row (the
-- event of the removal keeps who it was).
CREATE TABLE prospect_list_members (
    workspace_id      uuid        NOT NULL REFERENCES workspaces (id),
    id                uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    list_id           uuid        NOT NULL,
    person_id         uuid,
    organisation_id   uuid,
    status            text        NOT NULL DEFAULT 'to_contact'
                                  CHECK (status IN ('to_contact', 'contacted', 'replied', 'converted', 'excluded')),
    excluded_reason   text        CHECK (btrim(excluded_reason) <> '' AND excluded_reason = btrim(excluded_reason)
                                         AND length(excluded_reason) <= 500),
    added_by_kind     text        NOT NULL CHECK (app_actor_kind_ok(added_by_kind)),
    added_by_id       uuid,
    added_at          timestamptz NOT NULL DEFAULT now(),
    status_changed_at timestamptz NOT NULL DEFAULT now(),
    version           bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, list_id) REFERENCES prospect_lists (workspace_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    CONSTRAINT prospect_list_members_one CHECK (num_nonnulls(person_id, organisation_id) = 1),
    CONSTRAINT prospect_list_members_excluded CHECK ((status = 'excluded') = (excluded_reason IS NOT NULL))
);
CREATE UNIQUE INDEX prospect_list_members_person ON prospect_list_members (workspace_id, list_id, person_id)
    WHERE person_id IS NOT NULL;
CREATE UNIQUE INDEX prospect_list_members_organisation ON prospect_list_members (workspace_id, list_id, organisation_id)
    WHERE organisation_id IS NOT NULL;
CREATE INDEX prospect_list_members_list ON prospect_list_members (workspace_id, list_id, added_at, id);
-- A list's members of one status in the order they were added: a page of a rare status stays bound to
-- the index instead of walking the whole list (GET /v1/prospect-lists/{id}/members?status=).
CREATE INDEX prospect_list_members_list_status ON prospect_list_members (workspace_id, list_id, status, added_at, id);
CREATE INDEX prospect_list_members_of_person ON prospect_list_members (workspace_id, person_id) WHERE person_id IS NOT NULL;
CREATE INDEX prospect_list_members_of_organisation ON prospect_list_members (workspace_id, organisation_id)
    WHERE organisation_id IS NOT NULL;
CALL app_enable_tenant_rls('prospect_list_members');
GRANT SELECT, INSERT, UPDATE, DELETE ON prospect_list_members TO crm_app;
