-- Outreach rules as data (docs/SPEC.md §3.14 R-3.14.1 to R-3.14.6; docs/proposals/agents.md §3.7): package
-- server/internal/outreach. The rules by jurisdiction are rows, never code per country (CLAUDE.md, E4):
-- the rule sets the CRM ships, their rules and the map from country TLDs to countries are global
-- reference data seeded here, read-only to the app; what a workspace decides (the countries an admin
-- verified, the rules it adds, which only deny) are tenant tables. One function decides,
-- outreach_decide, so the command check, the eligibility queries and the analysis views agree.

-- +goose Up

-- A rule set the CRM ships, by key and version. A workspace uses the newest version of 'default'
-- unless outreach_settings pins another.
CREATE TABLE outreach_rule_sets (
    key         text    NOT NULL CHECK (key ~ '^[a-z][a-z0-9-]{0,62}$'),
    version     integer NOT NULL CHECK (version >= 1),
    description text    NOT NULL CHECK (btrim(description) <> ''),
    PRIMARY KEY (key, version)
);
GRANT SELECT ON outreach_rule_sets TO crm_app;

-- The rules of a rule set. Each denies; everything no rule denies is allowed. A rule matches a
-- jurisdiction candidate (a country, or none known), a channel, a contact basis and a relationship
-- status:
--   jurisdiction 'any' matches every candidate; 'countries' the countries listed; 'unverified' a
--   candidate the workspace has not verified, or none known (docs/assumptions/agents.md#a3);
--   channels, bases and statuses NULL match every one, else those listed.
-- A rule of 'countries' or 'any' is permanent: verifying a country lifts only 'unverified' rules.
-- overridable: a person may run the command anyway with a written reason (never an agent).
CREATE TABLE outreach_rules (
    rule_set     text     NOT NULL,
    version      integer  NOT NULL,
    key          text     NOT NULL CHECK (key ~ '^[A-Za-z0-9][A-Za-z0-9-]{0,63}$'),
    -- The order the rules are shown and reported in.
    position     smallint NOT NULL CHECK (position >= 1),
    jurisdiction text     NOT NULL CHECK (jurisdiction IN ('any', 'countries', 'unverified')),
    countries    text[]   CHECK (
        cardinality(countries) >= 1 AND array_position(countries, NULL) IS NULL
        AND array_to_string(countries, ',') ~ '^[A-Z]{2}(,[A-Z]{2})*$'
    ),
    channels     text[]   CHECK (cardinality(channels) >= 1 AND channels <@ ARRAY['email', 'phone', 'linkedin', 'sms']),
    bases        text[]   CHECK (
        cardinality(bases) >= 1 AND bases <@ ARRAY['cold', 'inbound', 'consent', 'existing_customer', 'referral']
    ),
    statuses     text[]   CHECK (
        cardinality(statuses) >= 1
        AND statuses <@ ARRAY['prospect', 'active', 'customer', 'former', 'partner', 'do_not_contact']
    ),
    permanent    boolean  NOT NULL GENERATED ALWAYS AS (jurisdiction <> 'unverified') STORED,
    overridable  boolean  NOT NULL,
    explanation  text     NOT NULL CHECK (btrim(explanation) <> '' AND char_length(explanation) <= 500),
    PRIMARY KEY (rule_set, version, key),
    UNIQUE (rule_set, version, position),
    FOREIGN KEY (rule_set, version) REFERENCES outreach_rule_sets (key, version),
    CONSTRAINT outreach_rules_countries CHECK ((jurisdiction = 'countries') = (countries IS NOT NULL))
);
GRANT SELECT ON outreach_rules TO crm_app;

-- Country-code top-level domains (IANA root zone database) and the country each hints at: an email
-- address's or a web domain's TLD is the jurisdiction hint when no country is known (§3.14). The TLD
-- is the ISO 3166-1 alpha-2 code in lower case, except uk (GB). Some ccTLDs are used generically
-- (io, co, ai, tv, me): they are listed with no country, so they hint at nothing. Generic TLDs
-- (com, eu, ...) are not listed.
CREATE TABLE country_tlds (
    tld     text PRIMARY KEY CHECK (tld ~ '^[a-z]{2}$'),
    country text CHECK (country ~ '^[A-Z]{2}$')
);
GRANT SELECT ON country_tlds TO crm_app;

-- The rule set a workspace uses; no row: the newest version of 'default'.
CREATE TABLE outreach_settings (
    workspace_id uuid        NOT NULL REFERENCES workspaces (id),
    rule_set     text        NOT NULL,
    version      integer     NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id),
    FOREIGN KEY (rule_set, version) REFERENCES outreach_rule_sets (key, version)
);
CALL app_enable_tenant_rls('outreach_settings');
GRANT SELECT, INSERT ON outreach_settings TO crm_app;

-- The countries an admin verified for cold outreach (§3.14 "Denied until verified"), with what they
-- checked. Verifying lifts only the rules of jurisdiction 'unverified' for that country.
CREATE TABLE outreach_verified_countries (
    workspace_id     uuid        NOT NULL REFERENCES workspaces (id),
    id               uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    country          text        NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
    note             text        NOT NULL CHECK (btrim(note) <> '' AND char_length(note) <= 1000),
    verified_by_kind text        NOT NULL CHECK (app_actor_kind_ok(verified_by_kind)),
    verified_by_id   uuid,
    verified_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    CONSTRAINT outreach_verified_countries_country UNIQUE (workspace_id, country)
);
CALL app_enable_tenant_rls('outreach_verified_countries');
GRANT SELECT, INSERT, DELETE ON outreach_verified_countries TO crm_app;

-- A workspace's own rules (docs/assumptions/agents.md#a6): they only deny, are permanent (verifying a
-- country lifts none) and overridable by a person with a reason. countries NULL: every jurisdiction,
-- an unknown one too; channels and bases NULL: every one.
CREATE TABLE outreach_workspace_rules (
    workspace_id    uuid        NOT NULL REFERENCES workspaces (id),
    id              uuid        NOT NULL CHECK (uuid_extract_version(id) = 7),
    key             text        NOT NULL CHECK (key ~ '^[A-Za-z0-9][A-Za-z0-9-]{0,63}$'),
    countries       text[]      CHECK (
        cardinality(countries) BETWEEN 1 AND 250 AND array_position(countries, NULL) IS NULL
        AND array_to_string(countries, ',') ~ '^[A-Z]{2}(,[A-Z]{2})*$'
    ),
    channels        text[]      CHECK (cardinality(channels) >= 1 AND channels <@ ARRAY['email', 'phone', 'linkedin', 'sms']),
    bases           text[]      CHECK (
        cardinality(bases) >= 1 AND bases <@ ARRAY['cold', 'inbound', 'consent', 'existing_customer', 'referral']
    ),
    explanation     text        NOT NULL DEFAULT '' CHECK (char_length(explanation) <= 500),
    created_by_kind text        NOT NULL CHECK (app_actor_kind_ok(created_by_kind)),
    created_by_id   uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id)
);
-- A key names one rule of the workspace, whatever its case (the seeded keys are checked by the command).
CREATE UNIQUE INDEX outreach_workspace_rules_key ON outreach_workspace_rules (workspace_id, lower(key));
CALL app_enable_tenant_rls('outreach_workspace_rules');
GRANT SELECT, INSERT, DELETE ON outreach_workspace_rules TO crm_app;

-- The rule set the current workspace uses (row-level security scopes outreach_settings): its setting,
-- else the newest version of 'default'. Defined once, so the decision (outreach_decide) and the rules
-- shown (the OutreachRuleSet query) cannot disagree.
-- +goose StatementBegin
CREATE FUNCTION outreach_rule_set()
    RETURNS TABLE (key text, version integer)
    LANGUAGE sql STABLE PARALLEL SAFE
AS $$
    SELECT coalesce((SELECT s.rule_set FROM outreach_settings s), 'default'),
           coalesce((SELECT s.version FROM outreach_settings s),
                    (SELECT max(rs.version) FROM outreach_rule_sets rs WHERE rs.key = 'default'))
$$;
-- +goose StatementEnd

-- The rules that deny an outreach command, for the current workspace (row-level security scopes the
-- verified countries, the workspace's rules and its settings): one row per denying rule and
-- jurisdiction candidate. countries are the candidates (the stricter rule wins: a rule denying any one
-- denies); empty or NULL: none is known, which counts as unverified. country in the result is the
-- candidate the rule denied, NULL for a rule of jurisdiction 'any' or an unknown jurisdiction. No row:
-- allowed. The order is stable, whatever the order of the candidates or of the rules' rows: the
-- seeded rules by position, then the workspace's by key, each by country. source (0: the set's rule,
-- 1: the workspace's) and position (the set's rule's; 0 for the workspace's) are that order, so a
-- caller merging the answers of several calls keeps it.
-- +goose StatementBegin
CREATE FUNCTION outreach_decide(countries text[], channel text, basis text, status text)
    RETURNS TABLE (rule text, jurisdiction text, country text, overridable boolean, permanent boolean, explanation text,
                   source integer, "position" integer)
    LANGUAGE sql STABLE PARALLEL SAFE
AS $$
    WITH rules AS (
        SELECT 0 AS source, r.position::integer AS position, r.key, r.jurisdiction, r.countries, r.channels,
               r.bases, r.statuses, r.overridable, r.permanent, r.explanation
        FROM outreach_rules r JOIN outreach_rule_set() rs ON r.rule_set = rs.key AND r.version = rs.version
        UNION ALL
        SELECT 1, 0, w.key, CASE WHEN w.countries IS NULL THEN 'any' ELSE 'countries' END, w.countries,
               w.channels, w.bases, NULL::text[], true, true, w.explanation
        FROM outreach_workspace_rules w
    ),
    candidates AS (
        SELECT DISTINCT c.code
        FROM unnest(CASE WHEN coalesce(cardinality(outreach_decide.countries), 0) = 0 THEN ARRAY[NULL::text] ELSE outreach_decide.countries END) AS c (code)
    ),
    matched AS (
        SELECT DISTINCT r.source, r.position, r.key, r.jurisdiction,
               CASE WHEN r.jurisdiction = 'any' THEN NULL ELSE c.code END AS country,
               r.overridable, r.permanent, r.explanation
        FROM rules r CROSS JOIN candidates c
        WHERE (r.channels IS NULL OR outreach_decide.channel = ANY (r.channels))
          AND (r.bases IS NULL OR outreach_decide.basis = ANY (r.bases))
          AND (r.statuses IS NULL OR outreach_decide.status = ANY (r.statuses))
          AND CASE r.jurisdiction
                  WHEN 'any' THEN true
                  WHEN 'countries' THEN c.code = ANY (r.countries)
                  ELSE c.code IS NULL
                       OR NOT EXISTS (SELECT FROM outreach_verified_countries v WHERE v.country = c.code)
              END
    )
    SELECT m.key, m.jurisdiction, m.country, m.overridable, m.permanent, m.explanation, m.source, m.position
    FROM matched m
    ORDER BY m.source, m.position, lower(m.key), m.country NULLS FIRST
$$;
-- +goose StatementEnd

-- The rule set the CRM ships (docs/proposals/agents.md §3.7). Germany, Austria and Switzerland restrict
-- unsolicited commercial email to businesses as well as consumers, so cold email there is denied for
-- good; every other country is denied cold email until an admin verifies it (the admin takes that
-- call, the CRM records it). The set covers email only (docs/assumptions/agents.md#a4); do-not-contact
-- covers every channel and no one overrides it (docs/assumptions/agents.md#a5).
INSERT INTO outreach_rule_sets (key, version, description) VALUES
    ('default', 1, 'The rules the CRM ships: no one is contacted once marked do-not-contact; no cold email to Germany, Austria or Switzerland; no cold email to a country the workspace has not verified. A safety net, not legal advice.');

INSERT INTO outreach_rules (rule_set, version, key, position, jurisdiction, countries, channels, bases, statuses, overridable, explanation) VALUES
    ('default', 1, 'do-not-contact', 1, 'any', NULL, NULL, NULL, ARRAY['do_not_contact'], false,
     'The relationship is marked do-not-contact: no one contacts them on any channel. Change the relationship''s status first; no override lifts this rule.'),
    ('default', 1, 'DACH-cold-email', 2, 'countries', ARRAY['DE', 'AT', 'CH'], ARRAY['email'], ARRAY['cold'], NULL, true,
     'Germany, Austria and Switzerland restrict unsolicited commercial email, to businesses as well as consumers. Verifying the country does not lift this rule.'),
    ('default', 1, 'unverified-cold-email', 3, 'unverified', NULL, ARRAY['email'], ARRAY['cold'], NULL, true,
     'Cold email is denied to a country no admin of this workspace has verified, and to a contact whose country is unknown. An admin lifts it for a country by verifying it.');

-- Every officially assigned ISO 3166-1 alpha-2 code with a delegated ccTLD, as its lower case, which
-- the IANA root zone database lists for it; not delegated: BL, BQ, EH, MF, UM. GB's is uk as well as gb.
INSERT INTO country_tlds (tld, country)
SELECT lower(code), code
FROM unnest(string_to_array(
    'AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ '
    'BA BB BD BE BF BG BH BI BJ BM BN BO BR BS BT BV BW BY BZ '
    'CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ '
    'DE DJ DK DM DO DZ '
    'EC EE EG ER ES ET '
    'FI FJ FK FM FO FR '
    'GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY '
    'HK HM HN HR HT HU '
    'ID IE IL IM IN IO IQ IR IS IT '
    'JE JM JO JP '
    'KE KG KH KI KM KN KP KR KW KY KZ '
    'LA LB LC LI LK LR LS LT LU LV LY '
    'MA MC MD ME MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ '
    'NA NC NE NF NG NI NL NO NP NR NU NZ '
    'OM '
    'PA PE PF PG PH PK PL PM PN PR PS PT PW PY '
    'QA '
    'RE RO RS RU RW '
    'SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ '
    'TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ '
    'UA UG US UY UZ '
    'VA VC VE VG VI VN VU '
    'WF WS '
    'YE YT '
    'ZA ZM ZW', ' ')) AS c (code);
INSERT INTO country_tlds (tld, country) VALUES ('uk', 'GB');
-- Used generically, whatever the country: no hint.
UPDATE country_tlds SET country = NULL WHERE tld IN ('io', 'co', 'ai', 'tv', 'me');
