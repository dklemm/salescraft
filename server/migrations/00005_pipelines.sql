-- The catalogue of the CRM core (docs/SPEC.md §3.2, §4.4): business lines get a colour, a default
-- currency and archiving; products; pipelines with their motion type; stages; lost reasons. Events
-- learn the business lines they touch (event_lines), so a reader never sees an event of a line hidden
-- from them.

-- +goose Up

-- The line colours are the design system's named line colours. Lines created before this migration
-- take indigo and EUR; the command sets both from now on.
ALTER TABLE business_lines
    ADD COLUMN colour text NOT NULL DEFAULT 'indigo'
        CHECK (colour IN ('indigo', 'blue', 'cyan', 'teal', 'green', 'lime', 'amber', 'orange', 'tomato', 'pink', 'violet', 'brown')),
    ADD COLUMN default_currency text NOT NULL DEFAULT 'EUR' CHECK (default_currency ~ '^[A-Z]{3}$'),
    ADD COLUMN archived_at timestamptz;
ALTER TABLE business_lines
    ALTER COLUMN colour DROP DEFAULT,
    ALTER COLUMN default_currency DROP DEFAULT;

-- Products of a business line (the unit product-led signals are attributed to, §3.10). A name is
-- unique among the line's products that are not archived, whatever its case.
CREATE TABLE products (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id uuid        NOT NULL,
    name             text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    archived_at      timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id)
);
CREATE UNIQUE INDEX products_name ON products (workspace_id, business_line_id, lower(name)) WHERE archived_at IS NULL;
CALL app_enable_tenant_rls('products');
GRANT SELECT, INSERT, UPDATE ON products TO crm_app;

-- Pipelines of a business line, in the order they were created. The motion type decides a deal's
-- fields and value (§3.4) and never changes. Positions are unique within the line, checked at the end
-- of each statement (DEFERRABLE), so one statement may renumber them.
CREATE TABLE pipelines (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id uuid        NOT NULL,
    name             text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    motion_type      text        NOT NULL CHECK (motion_type IN ('consulting', 'saas_sales', 'generic')),
    position         integer     NOT NULL CHECK (position >= 1),
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    archived_at      timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id),
    CONSTRAINT pipelines_position UNIQUE (workspace_id, business_line_id, position) DEFERRABLE
);
CREATE UNIQUE INDEX pipelines_name ON pipelines (workspace_id, business_line_id, lower(name)) WHERE archived_at IS NULL;
CALL app_enable_tenant_rls('pipelines');
GRANT SELECT, INSERT, UPDATE ON pipelines TO crm_app;

-- The stages of a pipeline, in order: a default win probability (0-100 %) and a rotting threshold in
-- days (NULL: deals in the stage never rot). A stage is deleted, not archived; deals (a later
-- migration) refer to it, so a stage that holds deals cannot be deleted until they are moved.
CREATE TABLE stages (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    pipeline_id     uuid        NOT NULL,
    name            text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    position        integer     NOT NULL CHECK (position >= 1),
    win_probability smallint    NOT NULL CHECK (win_probability BETWEEN 0 AND 100),
    rotting_days    integer     CHECK (rotting_days BETWEEN 1 AND 365),
    version         bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, pipeline_id) REFERENCES pipelines (workspace_id, id),
    CONSTRAINT stages_position UNIQUE (workspace_id, pipeline_id, position) DEFERRABLE
);
CREATE UNIQUE INDEX stages_name ON stages (workspace_id, pipeline_id, lower(name));
CALL app_enable_tenant_rls('stages');
GRANT SELECT, INSERT, UPDATE, DELETE ON stages TO crm_app;

-- The workspace's reasons for losing a deal, in order (a deal lost needs one, §3.6). A label is unique
-- among the reasons not archived, whatever its case; archived reasons stay for the deals that name them.
CREATE TABLE lost_reasons (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    id           uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    label        text        NOT NULL CHECK (btrim(label) <> '' AND label = btrim(label) AND length(label) <= 100),
    position     integer     NOT NULL CHECK (position >= 1),
    version      bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    PRIMARY KEY (workspace_id, id),
    CONSTRAINT lost_reasons_position UNIQUE (workspace_id, position) DEFERRABLE
);
CREATE UNIQUE INDEX lost_reasons_label ON lost_reasons (workspace_id, lower(label)) WHERE archived_at IS NULL;
CALL app_enable_tenant_rls('lost_reasons');
GRANT SELECT, INSERT, UPDATE ON lost_reasons TO crm_app;

-- The business lines an event's entities belong to, one row per event and line, written by the command
-- layer from the entity references in the event's transaction: a timeline leaves out an event naming a
-- line its reader may not see. Append-only like the events themselves.
CREATE TABLE event_lines (
    workspace_id     uuid NOT NULL REFERENCES workspaces (id),
    event_id         uuid NOT NULL,
    business_line_id uuid NOT NULL,
    PRIMARY KEY (workspace_id, event_id, business_line_id),
    FOREIGN KEY (workspace_id, event_id) REFERENCES events (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id)
);
CREATE INDEX event_lines_line ON event_lines (workspace_id, business_line_id);
CALL app_enable_tenant_rls('event_lines');
GRANT SELECT, INSERT ON event_lines TO crm_app;
