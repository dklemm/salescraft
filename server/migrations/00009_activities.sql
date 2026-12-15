-- Activities and notes (docs/SPEC.md §3.7): what a team plans and does with a deal, a person or an
-- organisation, and what it writes down about them. An activity has a type (one of the five built in,
-- which are code, or one of the workspace's own types below), is due on a day or at a time, may have an
-- assignee and is done or not; a completed activity touches its deal (deals.touched_at, the rotting
-- rule). A note is Markdown with its author. Both are linked to at least one record; one linked to a deal
-- belongs to the deal's business line (business_line_id) and is seen only by those who may see it.
-- Both are deleted softly and restored. Events are found by the records they name (the timeline).

-- +goose Up

-- An activity's deal is of its line: the composite foreign key below refers to this, so an activity
-- never holds a line other than its deal's. (A deal never changes its line.)
ALTER TABLE deals ADD CONSTRAINT deals_line_id UNIQUE (workspace_id, business_line_id, id);

-- A type's key: what activity_types.key takes and activities.type names, one rule for both, so a key a
-- type is created with is always one an activity may take.
CREATE FUNCTION app_type_key_ok(key text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN key ~ '^[a-z][a-z0-9_]{0,62}$';

-- The workspace's own activity types, besides the built-in call, meeting, email, task and deadline. A
-- key is stable (activities name their type by it), unique in the workspace, archived types included,
-- and never one of the built-in keys; a label is unique among the types in use, whatever its case.
CREATE TABLE activity_types (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    key          text        NOT NULL CHECK (app_type_key_ok(key)
                                             AND key NOT IN ('call', 'meeting', 'email', 'task', 'deadline')),
    label        text        NOT NULL CHECK (btrim(label) <> '' AND label = btrim(label) AND length(label) <= 100),
    icon         text        NOT NULL DEFAULT '' CHECK (icon ~ '^([a-z][a-z0-9-]{0,49})?$'),
    version      bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    PRIMARY KEY (workspace_id, id),
    CONSTRAINT activity_types_key UNIQUE (workspace_id, key)
);
CREATE UNIQUE INDEX activity_types_label ON activity_types (workspace_id, lower(label)) WHERE archived_at IS NULL;
CALL app_enable_tenant_rls('activity_types');
GRANT SELECT, INSERT, UPDATE ON activity_types TO crm_app;

-- An activity: due on a day (due_date) or at a time (due_at), exactly one; due_key orders both (a day
-- as its start in UTC). Done when done_at is set, by done_by_*. The type is a built-in key or an
-- activity_types key (checked by the command; archived types stay on the activities that have them).
CREATE TABLE activities (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    type             text        NOT NULL CHECK (app_type_key_ok(type)),
    subject          text        NOT NULL CHECK (btrim(subject) <> '' AND subject = btrim(subject) AND length(subject) <= 200),
    due_date         date,
    due_at           timestamptz,
    due_key          timestamptz NOT NULL GENERATED ALWAYS AS (coalesce(due_at, due_date::timestamp AT TIME ZONE 'UTC')) STORED,
    duration_minutes integer     CHECK (duration_minutes BETWEEN 1 AND 1440),
    assignee_id      uuid,
    done_at          timestamptz,
    done_by_kind     text        CHECK (app_actor_kind_ok(done_by_kind)),
    done_by_id       uuid,
    deal_id          uuid,
    person_id        uuid,
    organisation_id  uuid,
    business_line_id uuid,
    body             text        NOT NULL DEFAULT '' CHECK (length(body) <= 20000),
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    created_by_kind  text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id    uuid,
    deleted_at       timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id, deal_id) REFERENCES deals (workspace_id, business_line_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    FOREIGN KEY (workspace_id, assignee_id) REFERENCES memberships (workspace_id, user_id) ON DELETE SET NULL (assignee_id),
    CONSTRAINT activities_due CHECK (num_nonnulls(due_date, due_at) = 1),
    CONSTRAINT activities_linked CHECK (num_nonnulls(deal_id, person_id, organisation_id) >= 1),
    CONSTRAINT activities_line CHECK ((deal_id IS NULL) = (business_line_id IS NULL)),
    CONSTRAINT activities_done CHECK ((done_at IS NULL) = (done_by_kind IS NULL) AND (done_at IS NOT NULL OR done_by_id IS NULL))
);
-- The next open activity of a deal, the open activities of an assignee, and a workspace's open
-- activities (its due lists), by when they are due.
CREATE INDEX activities_deal_open ON activities (workspace_id, deal_id, due_key, id) WHERE done_at IS NULL AND deleted_at IS NULL;
CREATE INDEX activities_assignee_open ON activities (workspace_id, assignee_id, due_key, id) WHERE done_at IS NULL AND deleted_at IS NULL;
CREATE INDEX activities_open_due ON activities (workspace_id, due_key, id) WHERE done_at IS NULL AND deleted_at IS NULL;
CREATE INDEX activities_due ON activities (workspace_id, due_key, id);
CREATE INDEX activities_done ON activities (workspace_id, done_at, id) WHERE done_at IS NOT NULL;
CREATE INDEX activities_deal ON activities (workspace_id, deal_id);
CREATE INDEX activities_person ON activities (workspace_id, person_id);
CREATE INDEX activities_organisation ON activities (workspace_id, organisation_id);
CALL app_enable_tenant_rls('activities');
GRANT SELECT, INSERT, UPDATE ON activities TO crm_app;

-- A note: Markdown, by its author (a person, an agent or crmd), linked like an activity.
CREATE TABLE notes (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    body             text        NOT NULL CHECK (body ~ '[^[:space:]]' AND length(body) <= 100000),
    pinned           boolean     NOT NULL DEFAULT false,
    deal_id          uuid,
    person_id        uuid,
    organisation_id  uuid,
    business_line_id uuid,
    author_kind      text        NOT NULL CHECK (app_actor_kind_ok(author_kind)),
    author_id        uuid,
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    edited_at        timestamptz,
    deleted_at       timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id, deal_id) REFERENCES deals (workspace_id, business_line_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    CONSTRAINT notes_linked CHECK (num_nonnulls(deal_id, person_id, organisation_id) >= 1),
    CONSTRAINT notes_line CHECK ((deal_id IS NULL) = (business_line_id IS NULL))
);
CREATE INDEX notes_deal ON notes (workspace_id, deal_id, created_at);
CREATE INDEX notes_person ON notes (workspace_id, person_id, created_at);
CREATE INDEX notes_organisation ON notes (workspace_id, organisation_id, created_at);
CALL app_enable_tenant_rls('notes');
GRANT SELECT, INSERT, UPDATE ON notes TO crm_app;

-- A record's timeline finds the events that name it among their entities.
CREATE INDEX events_entities ON events USING gin (entities jsonb_path_ops);
