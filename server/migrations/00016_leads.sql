-- Leads (docs/SPEC.md §3.5; docs/proposals/inbound.md §3 "Leads"): package server/internal/lead. A lead
-- comes before any deal, in an inbox per business line: who it is (a person, an organisation, or both),
-- where it came from (source), where it stands (status) and what it scores. Its status ties its fields:
-- a converted lead names the deal it became, a disqualified one its reason. Leads are deleted softly and
-- restored.

-- +goose Up

-- A lead's product is of its line: the composite foreign key below refers to this.
ALTER TABLE products ADD CONSTRAINT products_line_id UNIQUE (workspace_id, business_line_id, id);

CREATE TABLE leads (
    workspace_id       uuid        NOT NULL REFERENCES workspaces (id),
    id                 uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id   uuid        NOT NULL,
    title              text        NOT NULL CHECK (btrim(title) <> '' AND title = btrim(title) AND length(title) <= 200),
    source             text        NOT NULL CHECK (source IN ('manual', 'import', 'ingest', 'agent', 'api')),
    status             text        NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'qualified', 'disqualified', 'converted')),
    -- The pipeline a conversion opens the deal in unless it names another: one of the lead's line.
    target_pipeline_id uuid,
    person_id          uuid,
    organisation_id    uuid,
    -- Set for the leads product ingest creates (one per person and product).
    product_id         uuid,
    owner_id           uuid,
    -- A score a person or an agent set, and who set it.
    score              smallint    CHECK (score BETWEEN 0 AND 100),
    score_by_kind      text        CHECK (app_actor_kind_ok(score_by_kind)),
    score_by_id        uuid,
    -- Written only by PQL rule evaluation: the rules the lead matched and the highest of their scores.
    pql_rule_ids       uuid[]      NOT NULL DEFAULT '{}',
    pql_score          smallint    CHECK (pql_score BETWEEN 0 AND 100),
    disqualify_reason  text        CHECK (disqualify_reason IN
                                          ('not_a_fit', 'no_budget', 'no_response', 'competitor', 'duplicate', 'spam', 'other')),
    disqualify_note    text        NOT NULL DEFAULT '' CHECK (disqualify_note = btrim(disqualify_note) AND length(disqualify_note) <= 1000),
    converted_deal_id  uuid,
    -- UTM fields, page URL and referrer (at most 4 KiB); the consent's wording, time and source URL.
    attribution        jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(attribution) = 'object' AND octet_length(attribution::text) <= 4096),
    consent            jsonb       CHECK (jsonb_typeof(consent) = 'object'),
    tags               text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 50),
    custom             jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(custom) = 'object'),
    version            bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at         timestamptz NOT NULL DEFAULT now(),
    created_by_kind    text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id      uuid,
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id, target_pipeline_id) REFERENCES pipelines (workspace_id, business_line_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id, product_id) REFERENCES products (workspace_id, business_line_id, id),
    FOREIGN KEY (workspace_id, owner_id) REFERENCES memberships (workspace_id, user_id) ON DELETE SET NULL (owner_id),
    FOREIGN KEY (workspace_id, business_line_id, converted_deal_id) REFERENCES deals (workspace_id, business_line_id, id),
    CONSTRAINT leads_subject CHECK (num_nonnulls(person_id, organisation_id) >= 1),
    CONSTRAINT leads_converted CHECK ((status = 'converted') = (converted_deal_id IS NOT NULL)),
    CONSTRAINT leads_disqualified CHECK ((status = 'disqualified') = (disqualify_reason IS NOT NULL)
                                         AND (status = 'disqualified' OR disqualify_note = '')),
    CONSTRAINT leads_score_by CHECK ((score IS NULL) = (score_by_kind IS NULL) AND (score IS NOT NULL OR score_by_id IS NULL)),
    CONSTRAINT leads_pql CHECK ((pql_score IS NULL) = (cardinality(pql_rule_ids) = 0))
);
-- The inbox: a line's leads of a status, newest first.
CREATE INDEX leads_inbox ON leads (workspace_id, business_line_id, status, created_at);
-- The inbox's order (ListLeads): the new PQLs first, then newest first. A page reads it in order and
-- stops at its limit, rather than sorting every lead of the workspace. The sort key is written exactly
-- as ListLeads writes it; not partial, so the plan holds whether the deleted leads are asked for or not.
CREATE INDEX leads_inbox_order ON leads (workspace_id, (status = 'new' AND pql_score IS NOT NULL) DESC, created_at DESC, id DESC);
CREATE INDEX leads_person ON leads (workspace_id, person_id);
CREATE INDEX leads_organisation ON leads (workspace_id, organisation_id);
CREATE INDEX leads_owner ON leads (workspace_id, owner_id);
CREATE INDEX leads_converted_deal ON leads (workspace_id, converted_deal_id) WHERE converted_deal_id IS NOT NULL;
-- One lead per person and product (docs/assumptions/inbound.md#a7).
CREATE UNIQUE INDEX leads_person_product ON leads (workspace_id, person_id, product_id)
    WHERE product_id IS NOT NULL AND deleted_at IS NULL;
-- Global search finds leads by title (pg_trgm, migration 10).
CREATE INDEX leads_title_trgm ON leads USING gin (lower(title) gin_trgm_ops);
CALL app_enable_tenant_rls('leads');
GRANT SELECT, INSERT, UPDATE ON leads TO crm_app;
