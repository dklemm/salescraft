-- People, organisations and their relationships with the business lines (docs/SPEC.md §3.3, §4.4).
-- People and organisations belong to the whole workspace (D2); a relationship belongs to one line. An
-- email belongs to one person and a domain to one organisation in a workspace, deleted ones included,
-- so creating a record that matches an existing one finds it (dedupe). Records are deleted softly
-- (deleted_at) and restored; merged_into is set by the merge commands (a later step) on the record
-- merged away. Owners are members of the workspace: removing a member leaves their records unowned.

-- +goose Up

-- The kinds of actor a command runs as, defined once (as 00004 did for emails and roles): the records
-- below say who created them with it. events.actor_kind and idempotency_keys.actor_kind (00002) still
-- carry their own copy of the list; a migration that adds a kind changes this function and those two.
CREATE FUNCTION app_actor_kind_ok(kind text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN kind IN ('user', 'agent', 'system');

-- An organisation. Text fields not known are '' (never NULL); country is an ISO 3166-1 alpha-2 code
-- or ''; size is one of the buckets or ''. custom holds the custom field values by key (§3.8), as the
-- validator in server/internal/customfield normalised them.
CREATE TABLE organisations (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    name            text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 200),
    street          text        NOT NULL DEFAULT '' CHECK (street = btrim(street) AND length(street) <= 200),
    postal_code     text        NOT NULL DEFAULT '' CHECK (postal_code = btrim(postal_code) AND length(postal_code) <= 20),
    city            text        NOT NULL DEFAULT '' CHECK (city = btrim(city) AND length(city) <= 200),
    region          text        NOT NULL DEFAULT '' CHECK (region = btrim(region) AND length(region) <= 200),
    country         text        NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    size            text        NOT NULL DEFAULT ''
        CHECK (size IN ('', '1-10', '11-50', '51-200', '201-500', '501-1000', '1001-5000', '5001+')),
    industry        text        NOT NULL DEFAULT '' CHECK (industry = btrim(industry) AND length(industry) <= 100),
    custom          jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(custom) = 'object'),
    owner_id        uuid,
    merged_into     uuid,
    version         bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at      timestamptz NOT NULL DEFAULT now(),
    created_by_kind text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id   uuid,
    deleted_at      timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, owner_id) REFERENCES memberships (workspace_id, user_id) ON DELETE SET NULL (owner_id),
    FOREIGN KEY (workspace_id, merged_into) REFERENCES organisations (workspace_id, id),
    CONSTRAINT organisations_merged_are_deleted CHECK (merged_into IS NULL OR deleted_at IS NOT NULL)
);
CREATE INDEX organisations_name ON organisations (workspace_id, lower(name), id);
CREATE INDEX organisations_owner ON organisations (workspace_id, owner_id);
CALL app_enable_tenant_rls('organisations');
GRANT SELECT, INSERT, UPDATE ON organisations TO crm_app;

-- An organisation's domains, in order (the first is its main one): lower-case, without www., an
-- internationalised domain as its A-label (xn--...). A domain belongs to one organisation of the
-- workspace, deleted ones included.
CREATE TABLE organisation_domains (
    workspace_id    uuid    NOT NULL REFERENCES workspaces (id),
    organisation_id uuid    NOT NULL,
    domain          text    NOT NULL CHECK (domain ~ '^[a-z0-9.-]+$' AND length(domain) <= 253),
    position        integer NOT NULL CHECK (position >= 1),
    PRIMARY KEY (workspace_id, domain),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    CONSTRAINT organisation_domains_position UNIQUE (workspace_id, organisation_id, position)
);
CALL app_enable_tenant_rls('organisation_domains');
GRANT SELECT, INSERT, DELETE ON organisation_domains TO crm_app;

-- A person. As for organisations: '' for text not known, country an ISO 3166-1 alpha-2 code or ''.
CREATE TABLE people (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    name            text        NOT NULL CHECK (btrim(name) <> '' AND name = btrim(name) AND length(name) <= 200),
    title           text        NOT NULL DEFAULT '' CHECK (title = btrim(title) AND length(title) <= 200),
    country         text        NOT NULL DEFAULT '' CHECK (country = '' OR country ~ '^[A-Z]{2}$'),
    custom          jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(custom) = 'object'),
    owner_id        uuid,
    merged_into     uuid,
    version         bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at      timestamptz NOT NULL DEFAULT now(),
    created_by_kind text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id   uuid,
    deleted_at      timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, owner_id) REFERENCES memberships (workspace_id, user_id) ON DELETE SET NULL (owner_id),
    FOREIGN KEY (workspace_id, merged_into) REFERENCES people (workspace_id, id),
    CONSTRAINT people_merged_are_deleted CHECK (merged_into IS NULL OR deleted_at IS NOT NULL)
);
CREATE INDEX people_name ON people (workspace_id, lower(name), id);
CREATE INDEX people_owner ON people (workspace_id, owner_id);
CALL app_enable_tenant_rls('people');
GRANT SELECT, INSERT, UPDATE ON people TO crm_app;

-- A person's email addresses, in order (the first is the main one): trimmed and lower-cased, the
-- domain as its A-label. An address belongs to one person of the workspace, deleted ones included.
CREATE TABLE person_emails (
    workspace_id uuid    NOT NULL REFERENCES workspaces (id),
    person_id    uuid    NOT NULL,
    email        text    NOT NULL CHECK (app_email_ok(email) AND position('@' IN email) > 1),
    position     integer NOT NULL CHECK (position >= 1),
    PRIMARY KEY (workspace_id, email),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    CONSTRAINT person_emails_position UNIQUE (workspace_id, person_id, position)
);
CALL app_enable_tenant_rls('person_emails');
GRANT SELECT, INSERT, DELETE ON person_emails TO crm_app;

-- A person's phone numbers, in order, as entered, with an optional label ("mobile", "work").
CREATE TABLE person_phones (
    workspace_id uuid    NOT NULL REFERENCES workspaces (id),
    person_id    uuid    NOT NULL,
    position     integer NOT NULL CHECK (position >= 1),
    label        text    NOT NULL DEFAULT '' CHECK (label = btrim(label) AND length(label) <= 50),
    number       text    NOT NULL CHECK (btrim(number) <> '' AND number = btrim(number) AND length(number) <= 50),
    PRIMARY KEY (workspace_id, person_id, position),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id)
);
CALL app_enable_tenant_rls('person_phones');
GRANT SELECT, INSERT, DELETE ON person_phones TO crm_app;

-- The organisations a person works for, with their job title there; at most one is their main one.
CREATE TABLE person_organisations (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    person_id       uuid        NOT NULL,
    organisation_id uuid        NOT NULL,
    job_title       text        NOT NULL DEFAULT '' CHECK (job_title = btrim(job_title) AND length(job_title) <= 200),
    is_primary      boolean     NOT NULL DEFAULT false,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, person_id, organisation_id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id)
);
CREATE UNIQUE INDEX person_organisations_primary ON person_organisations (workspace_id, person_id) WHERE is_primary;
CREATE INDEX person_organisations_organisation ON person_organisations (workspace_id, organisation_id);
CALL app_enable_tenant_rls('person_organisations');
GRANT SELECT, INSERT, UPDATE, DELETE ON person_organisations TO crm_app;

-- A person's or an organisation's standing with one business line (exactly one of the two): status,
-- contact basis (what the outreach rules decide on, §3.14), owner, tags and custom values. A subject
-- has at most one relationship in use per line; a deleted one stays for the record.
CREATE TABLE relationships (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    business_line_id uuid        NOT NULL,
    person_id        uuid,
    organisation_id  uuid,
    status           text        NOT NULL
        CHECK (status IN ('prospect', 'active', 'customer', 'former', 'partner', 'do_not_contact')),
    contact_basis    text        NOT NULL
        CHECK (contact_basis IN ('cold', 'inbound', 'consent', 'existing_customer', 'referral')),
    owner_id         uuid,
    tags             text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 50),
    custom           jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(custom) = 'object'),
    version          bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    created_by_kind  text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id    uuid,
    deleted_at       timestamptz,
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, business_line_id) REFERENCES business_lines (workspace_id, id),
    FOREIGN KEY (workspace_id, person_id) REFERENCES people (workspace_id, id),
    FOREIGN KEY (workspace_id, organisation_id) REFERENCES organisations (workspace_id, id),
    FOREIGN KEY (workspace_id, owner_id) REFERENCES memberships (workspace_id, user_id) ON DELETE SET NULL (owner_id),
    CONSTRAINT relationships_one_subject CHECK (num_nonnulls(person_id, organisation_id) = 1)
);
CREATE UNIQUE INDEX relationships_person_line ON relationships (workspace_id, person_id, business_line_id)
    WHERE person_id IS NOT NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX relationships_organisation_line ON relationships (workspace_id, organisation_id, business_line_id)
    WHERE organisation_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX relationships_line ON relationships (workspace_id, business_line_id, status);
CREATE INDEX relationships_owner ON relationships (workspace_id, owner_id);
CALL app_enable_tenant_rls('relationships');
GRANT SELECT, INSERT, UPDATE ON relationships TO crm_app;
