-- PQL rules (docs/SPEC.md R-3.10.8, R-3.10.9; docs/proposals/inbound.md §3 "PQL rules"; D16): package
-- server/internal/pql, commands pql_rule.*. A rule belongs to one product: "all of these conditions"
-- over a person's signals of the product, with the score a match gives the lead. Its conditions are a
-- JSON array that Go validates against a closed schema (pql.ValidateConditions) before it is stored;
-- the database only bounds it. Rules are deleted softly (a lead keeps the ids of the rules its last
-- evaluation matched), never removed.

-- +goose Up

CREATE TABLE pql_rules (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    -- The product's line, kept with the rule so line access is checked without reading the product.
    business_line_id uuid        NOT NULL,
    product_id       uuid        NOT NULL,
    name             text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 100),
    score            smallint    NOT NULL CHECK (score BETWEEN 1 AND 100),
    conditions       jsonb       NOT NULL CHECK (jsonb_typeof(conditions) = 'array' AND jsonb_array_length(conditions) BETWEEN 1 AND 10
                                                 AND octet_length(conditions::text) <= 8192),
    active           boolean     NOT NULL DEFAULT true,
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    created_by_kind  text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id    uuid,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id, product_id) REFERENCES products (workspace_id, business_line_id, id)
);
-- A product's rules, oldest first (the list, and the rules an evaluation reads).
CREATE INDEX pql_rules_product ON pql_rules (workspace_id, product_id, created_at, id);
CALL app_enable_tenant_rls('pql_rules');
-- The app role changes what pql_rule.update and pql_rule.delete change, never a rule's product.
GRANT SELECT, INSERT, UPDATE (name, score, conditions, active, version, updated_at, deleted_at) ON pql_rules TO crm_app;

-- The leads a rule change evaluates again: a product's leads in use, by status.
CREATE INDEX leads_product ON leads (workspace_id, product_id, status)
    WHERE product_id IS NOT NULL AND deleted_at IS NULL;

