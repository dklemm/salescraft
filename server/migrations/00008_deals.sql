-- Deals and their history of stages (docs/SPEC.md §3.4, §3.6, §4.4). A deal belongs to one business
-- line, sits in a stage of one of its pipelines and takes the pipeline's motion type, which decides
-- its fields and how its value is computed; the value itself is computed by the command (package
-- server/internal/deal) and stored, so lists, the board and reports sum it without recomputing.
-- Deals are deleted softly (deleted_at) and restored. Owners are members: removing a member leaves
-- their deals unowned.

-- +goose Up

-- A deal's pipeline is of its line and its stage of its pipeline: the composite foreign keys below
-- refer to these, so the database never holds a deal whose stage is in another pipeline.
ALTER TABLE pipelines ADD CONSTRAINT pipelines_line_id UNIQUE (workspace_id, business_line_id, id);
ALTER TABLE stages ADD CONSTRAINT stages_pipeline_id UNIQUE (workspace_id, pipeline_id, id);

-- A deal. The motion fields of the other motion types are NULL (one CHECK per motion type), and the
-- consulting fields of the other fee types too. Money is integer minor units of the deal's currency,
-- never negative; estimated_units is a decimal (days or hours). rank orders the open deals of a stage
-- on the board (byte order, COLLATE "C": digits before lower-case letters; never ending in 0, so there
-- is always room before a key). stage_entered_at is when the deal entered its stage, touched_at when
-- it was last touched (a stage change; a completed activity, from migration 9).
CREATE TABLE deals (
    workspace_id        uuid        NOT NULL REFERENCES workspaces (id),
    id                  uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id    uuid        NOT NULL,
    pipeline_id         uuid        NOT NULL,
    stage_id            uuid        NOT NULL,
    motion_type         text        NOT NULL CHECK (motion_type IN ('consulting', 'saas_sales', 'generic')),
    title               text        NOT NULL CHECK (btrim(title) <> '' AND title = btrim(title) AND length(title) <= 200),
    organisation_id     uuid,
    owner_id            uuid,
    status              text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'won', 'lost')),
    won_at              timestamptz,
    lost_at             timestamptz,
    lost_reason_id      uuid,
    lost_comment        text        NOT NULL DEFAULT '' CHECK (lost_comment = btrim(lost_comment) AND length(lost_comment) <= 1000),
    expected_close_date date,
    currency            text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    value_minor         bigint      NOT NULL DEFAULT 0 CHECK (value_minor >= 0),
    -- consulting
    fee_type            text        CHECK (fee_type IN ('fixed', 'time_and_materials', 'retainer')),
    fixed_fee_minor     bigint      CHECK (fixed_fee_minor >= 0),
    rate_minor          bigint      CHECK (rate_minor >= 0),
    rate_unit           text        CHECK (rate_unit IN ('day', 'hour')),
    estimated_units     numeric(12, 2) CHECK (estimated_units >= 0),
    monthly_fee_minor   bigint      CHECK (monthly_fee_minor >= 0),
    retainer_months     integer     CHECK (retainer_months BETWEEN 1 AND 600),
    expected_start      date,
    -- saas_sales
    product_id          uuid,
    plan                text        CHECK (plan = btrim(plan) AND btrim(plan) <> '' AND length(plan) <= 100),
    seats               integer     CHECK (seats BETWEEN 1 AND 10000000),
    mrr_minor           bigint      CHECK (mrr_minor >= 0),
    term_months         integer     CHECK (term_months BETWEEN 1 AND 600),
    trial_start         date,
    trial_end           date,
    -- generic
    amount_minor        bigint      CHECK (amount_minor >= 0),
    tags                text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 50),
    custom              jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(custom) = 'object'),
    rank                text        COLLATE "C" NOT NULL CHECK (rank ~ '^[0-9a-z]*[1-9a-z]$' AND length(rank) <= 32),
    stage_entered_at    timestamptz NOT NULL DEFAULT now(),
    touched_at          timestamptz NOT NULL DEFAULT now(),
    version             bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at          timestamptz NOT NULL DEFAULT now(),
    created_by_kind     text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id       uuid,
    deleted_at          timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id, pipeline_id) REFERENCES pipelines (workspace_id, business_line_id, id),
    FOREIGN KEY (workspace_id, pipeline_id, stage_id) REFERENCES stages (workspace_id, pipeline_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    FOREIGN KEY (workspace_id, owner_id) REFERENCES memberships (workspace_id, user_id) ON DELETE SET NULL (owner_id),
    FOREIGN KEY (workspace_id, lost_reason_id) REFERENCES lost_reasons (workspace_id, id),
    FOREIGN KEY (workspace_id, product_id) REFERENCES products (workspace_id, id),
    CONSTRAINT deals_status_times CHECK (
        (status = 'open' AND won_at IS NULL AND lost_at IS NULL AND lost_reason_id IS NULL AND lost_comment = '')
        OR (status = 'won' AND won_at IS NOT NULL AND lost_at IS NULL AND lost_reason_id IS NULL AND lost_comment = '')
        OR (status = 'lost' AND lost_at IS NOT NULL AND won_at IS NULL AND lost_reason_id IS NOT NULL)),
    CONSTRAINT deals_consulting_fields CHECK (motion_type = 'consulting' OR num_nonnulls(
        fee_type, fixed_fee_minor, rate_minor, rate_unit, estimated_units, monthly_fee_minor, retainer_months, expected_start) = 0),
    CONSTRAINT deals_saas_fields CHECK (motion_type = 'saas_sales' OR num_nonnulls(
        product_id, plan, seats, mrr_minor, term_months, trial_start, trial_end) = 0),
    CONSTRAINT deals_generic_fields CHECK (motion_type = 'generic' OR amount_minor IS NULL),
    CONSTRAINT deals_fee_type_fields CHECK (
        (fixed_fee_minor IS NULL OR fee_type IS NOT DISTINCT FROM 'fixed')
        AND (num_nonnulls(rate_minor, rate_unit, estimated_units) = 0 OR fee_type IS NOT DISTINCT FROM 'time_and_materials')
        AND (num_nonnulls(monthly_fee_minor, retainer_months) = 0 OR fee_type IS NOT DISTINCT FROM 'retainer')),
    CONSTRAINT deals_trial CHECK (trial_start IS NULL OR trial_end IS NULL OR trial_end >= trial_start)
);
CREATE INDEX deals_column ON deals (workspace_id, stage_id, rank, id) WHERE status = 'open' AND deleted_at IS NULL;
CREATE INDEX deals_line ON deals (workspace_id, business_line_id, id);
CREATE INDEX deals_pipeline ON deals (workspace_id, pipeline_id, status);
CREATE INDEX deals_stage ON deals (workspace_id, pipeline_id, stage_id);
CREATE INDEX deals_organisation ON deals (workspace_id, organisation_id);
CREATE INDEX deals_owner ON deals (workspace_id, owner_id);
CALL app_enable_tenant_rls('deals');
GRANT SELECT, INSERT, UPDATE ON deals TO crm_app;

-- The people of a deal, each once, with their role in it.
CREATE TABLE deal_people (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    deal_id      uuid        NOT NULL,
    person_id    uuid        NOT NULL,
    role         text        NOT NULL
        CHECK (role IN ('decision_maker', 'champion', 'influencer', 'user', 'blocker', 'other')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, deal_id, person_id),
    FOREIGN KEY (workspace_id, deal_id) REFERENCES deals (workspace_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id)
);
CREATE INDEX deal_people_person ON deal_people (workspace_id, person_id);
CALL app_enable_tenant_rls('deal_people');
GRANT SELECT, INSERT, UPDATE, DELETE ON deal_people TO crm_app;

-- Every stage a deal entered, written by the command that moved it (its first stage on create, with
-- no from_stage_id), so reports read conversion and time in stage from rows instead of event JSON.
-- The stages are kept as ids without a foreign key: a stage deleted later (its deals moved first)
-- stays in the history. Append-only: the app role may insert and read rows, never change them.
CREATE TABLE deal_stage_changes (
    workspace_id  uuid        NOT NULL REFERENCES workspaces (id),
    id            uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    deal_id       uuid        NOT NULL,
    from_stage_id uuid,
    to_stage_id   uuid        NOT NULL,
    changed_at    timestamptz NOT NULL DEFAULT now(),
    actor_kind    text        NOT NULL CHECK (app_actor_kind_ok(actor_kind)),
    actor_id      uuid,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, deal_id) REFERENCES deals (workspace_id, id),
    CONSTRAINT deal_stage_changes_moved CHECK (from_stage_id IS DISTINCT FROM to_stage_id)
);
CREATE INDEX deal_stage_changes_deal ON deal_stage_changes (workspace_id, deal_id, changed_at);
CALL app_enable_tenant_rls('deal_stage_changes');
GRANT SELECT, INSERT ON deal_stage_changes TO crm_app;
