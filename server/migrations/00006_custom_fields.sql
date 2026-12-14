-- Custom fields (docs/SPEC.md §3.8): the definitions of the typed fields a workspace adds to people,
-- organisations, relationships, deals and leads, for the whole workspace or one business line. The
-- values live on the records themselves (a custom jsonb column, with the records' own migrations),
-- checked by the validator in server/internal/customfield on every write.

-- +goose Up

-- A field's key is stable: it names the value in every record and in the API, never changes, and is
-- never taken again within its entity type, archived fields included (their values stay in the
-- records). Fields of one business line exist only for the records that belong to a line
-- (relationships, deals, leads). Select fields carry their options, each with a stable key; other
-- types carry none. Positions order the fields of one entity type and scope (the workspace, or one
-- line), unique at the end of each statement (DEFERRABLE), so one statement may renumber them.
CREATE TABLE custom_field_defs (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    entity_type      text        NOT NULL CHECK (entity_type IN ('person', 'organisation', 'relationship', 'deal', 'lead')),
    business_line_id uuid,
    key              text        NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,62}$'),
    label            text        NOT NULL CHECK (btrim(label) <> '' AND label = btrim(label) AND length(label) <= 100),
    type             text        NOT NULL CHECK (type IN ('text', 'long_text', 'number', 'money', 'date', 'boolean',
                                                          'single_select', 'multi_select', 'url', 'person_ref', 'org_ref')),
    options          jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(options) = 'array'),
    required         boolean     NOT NULL DEFAULT false,
    position         integer     NOT NULL CHECK (position >= 1),
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    archived_at      timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id),
    CONSTRAINT custom_field_defs_line_records CHECK (business_line_id IS NULL OR entity_type IN ('relationship', 'deal', 'lead')),
    CONSTRAINT custom_field_defs_options CHECK (type IN ('single_select', 'multi_select') OR options = '[]'::jsonb),
    CONSTRAINT custom_field_defs_position UNIQUE NULLS NOT DISTINCT (workspace_id, entity_type, business_line_id, position) DEFERRABLE
);
CREATE UNIQUE INDEX custom_field_defs_key ON custom_field_defs (workspace_id, entity_type, key);
CREATE UNIQUE INDEX custom_field_defs_label ON custom_field_defs (workspace_id, entity_type, business_line_id, lower(label))
    NULLS NOT DISTINCT WHERE archived_at IS NULL;
CALL app_enable_tenant_rls('custom_field_defs');
GRANT SELECT, INSERT, UPDATE ON custom_field_defs TO crm_app;
