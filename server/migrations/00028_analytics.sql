-- The query tool's database side (docs/SPEC.md §4.4 "The query role", R-3.13.10;
-- docs/proposals/agents.md §3.6): the checks on the query role crm_query, the schema analytics with
-- its curated views, and app_line_visible, which scopes them to the business lines the reader may see.
--
-- The views are owned by the migration owner, so they read the tables with its privileges; the owner is
-- held to row-level security (FORCE), so every view shows only the transaction's workspace. Each is a
-- security barrier: a condition of the caller's query never runs on a row the view's own conditions
-- leave out. crm_query has USAGE on analytics and SELECT on its views, nothing in public.

-- +goose Up

-- Why the query role is not safe to read as, or NULL when it is: it must exist, not log in, hold no
-- attribute that steps around row-level security or creates roles, be a member of no role, be a role
-- crm_app may SET ROLE to, and be unable to execute the functions that change a session's state
-- (store.SessionFunctionsSQL takes them from PUBLIC; only a superuser can). Migration 28 refuses a
-- database where it answers a reason, and the query tool checks it before every query. With the query
-- tool off (the session setting crm.query_tool is 'off': CRM_QUERY_TOOL=off, for a Postgres without a
-- superuser), the migration takes a role that may still execute those functions, the one reason only
-- a superuser can fix (assumed 2026-12-22, not confirmed; docs/assumptions/managed-postgres.md#a3);
-- it checks them last, so that reason means every other check passed.
-- +goose StatementBegin
CREATE FUNCTION app_query_role_problem() RETURNS text
    LANGUAGE plpgsql STABLE
    SET search_path = pg_catalog
AS $$
DECLARE
    r pg_roles;
    f regprocedure;
BEGIN
    SELECT * INTO r FROM pg_roles WHERE rolname = 'crm_query';
    IF NOT FOUND THEN
        RETURN 'role crm_query does not exist: create it (NOLOGIN) and grant it to crm_app WITH INHERIT FALSE, SET TRUE before migrating';
    END IF;
    IF r.rolcanlogin THEN
        RETURN 'role crm_query must not log in (NOLOGIN)';
    END IF;
    IF r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication THEN
        RETURN 'role crm_query must be NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB NOREPLICATION';
    END IF;
    IF EXISTS (SELECT FROM pg_auth_members m WHERE m.member = r.oid) THEN
        RETURN 'role crm_query must be a member of no role';
    END IF;
    IF NOT pg_has_role('crm_app', r.oid, 'SET') THEN
        RETURN 'role crm_app must be granted crm_query WITH SET TRUE';
    END IF;
    SELECT p.oid::regprocedure INTO f FROM pg_proc p
    WHERE p.pronamespace = 'pg_catalog'::regnamespace
      AND (p.proname IN ('set_config', 'pg_notify', 'setseed') OR p.proname ~ '^pg_(try_)?advisory_')
      AND has_function_privilege(r.oid, p.oid, 'EXECUTE')
    ORDER BY p.oid::regprocedure::text
    LIMIT 1;
    IF FOUND THEN
        RETURN format('role crm_query may execute %s: a superuser must revoke it from PUBLIC (deploy/compose.yml, db-init)', f);
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_query_role_problem() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_query_role_problem() TO crm_app;

-- +goose StatementBegin
DO $$
DECLARE
    problem text := app_query_role_problem();
BEGIN
    IF problem IS NOT NULL
       AND NOT (current_setting('crm.query_tool', true) IS NOT DISTINCT FROM 'off' AND problem LIKE 'role crm_query may execute %') THEN
        RAISE EXCEPTION '%', problem;
    END IF;
END
$$;
-- +goose StatementEnd

-- Whether the business line is one the reader may see: app.line_scope, which the query tool sets for
-- its transaction only, is 'all' or the lines' ids separated by commas. Unset or empty: none, so a
-- view read without a scope shows no line's rows.
CREATE FUNCTION app_line_visible(line uuid) RETURNS boolean
    LANGUAGE sql STABLE PARALLEL SAFE
    RETURN CASE coalesce(current_setting('app.line_scope', true), '')
        WHEN '' THEN false
        WHEN 'all' THEN true
        ELSE line = ANY (string_to_array(current_setting('app.line_scope', true), ',')::uuid[])
    END;

CREATE SCHEMA analytics;
REVOKE ALL ON SCHEMA analytics FROM PUBLIC;
GRANT USAGE ON SCHEMA analytics TO crm_query;
COMMENT ON SCHEMA analytics IS 'The curated views the query tool reads (docs/SPEC.md R-3.13.10).';

CREATE VIEW analytics.business_lines WITH (security_barrier) AS
SELECT l.id, l.name, l.colour, l.default_currency, l.created_at, l.archived_at
FROM public.business_lines l
WHERE app_line_visible(l.id);
COMMENT ON VIEW analytics.business_lines IS 'The business lines you may see, archived ones too.';

CREATE VIEW analytics.products WITH (security_barrier) AS
SELECT p.id, p.business_line_id, p.name, p.created_at, p.archived_at
FROM public.products p
WHERE app_line_visible(p.business_line_id);
COMMENT ON VIEW analytics.products IS 'The products of the lines you may see, archived ones too.';

CREATE VIEW analytics.pipelines WITH (security_barrier) AS
SELECT p.id, p.business_line_id, p.name, p.motion_type, p.position, p.created_at, p.archived_at
FROM public.pipelines p
WHERE app_line_visible(p.business_line_id);
COMMENT ON VIEW analytics.pipelines IS 'The pipelines of the lines you may see, archived ones too; motion_type: consulting, sales_saas or plg_saas.';

CREATE VIEW analytics.stages WITH (security_barrier) AS
SELECT s.id, s.pipeline_id, p.business_line_id, s.name, s.position, s.win_probability, s.rotting_days, s.created_at
FROM public.stages s
JOIN public.pipelines p ON p.workspace_id = s.workspace_id AND p.id = s.pipeline_id
WHERE app_line_visible(p.business_line_id);
COMMENT ON VIEW analytics.stages IS 'The stages of the pipelines you may see, in position order within each; win_probability in percent, rotting_days NULL when the stage never rots.';

CREATE VIEW analytics.deals WITH (security_barrier) AS
SELECT d.id, d.business_line_id, d.pipeline_id, d.stage_id, d.motion_type, d.title, d.organisation_id, d.owner_id,
       d.status, d.won_at, d.lost_at, d.lost_reason_id, d.lost_comment, d.expected_close_date, d.currency, d.value_minor,
       d.fee_type, d.fixed_fee_minor, d.rate_minor, d.rate_unit, d.estimated_units, d.monthly_fee_minor, d.retainer_months,
       d.expected_start, d.product_id, d.plan, d.seats, d.mrr_minor, d.term_months, d.trial_start, d.trial_end,
       d.amount_minor, d.tags, d.custom, d.stage_entered_at, d.touched_at, d.created_at, d.created_by_kind,
       d.created_by_id, d.deleted_at
FROM public.deals d
WHERE app_line_visible(d.business_line_id);
COMMENT ON VIEW analytics.deals IS 'The deals of the lines you may see, deleted ones too (deleted_at). Amounts are integer minor units of currency (value_minor: the deal''s value); status open, won or lost.';

CREATE VIEW analytics.deal_people WITH (security_barrier) AS
SELECT dp.deal_id, dp.person_id, dp.role, dp.created_at
FROM public.deal_people dp
JOIN public.deals d ON d.workspace_id = dp.workspace_id AND d.id = dp.deal_id
WHERE app_line_visible(d.business_line_id);
COMMENT ON VIEW analytics.deal_people IS 'The people on the deals you may see, with their role on the deal.';

CREATE VIEW analytics.people WITH (security_barrier) AS
SELECT p.id, p.name, p.title, p.country, p.custom, p.owner_id, p.merged_into, p.created_at, p.created_by_kind,
       p.created_by_id, p.deleted_at
FROM public.people p;
COMMENT ON VIEW analytics.people IS 'Every person of the workspace, deleted and merged ones too (deleted_at, merged_into); country an ISO 3166-1 alpha-2 code or empty.';

CREATE VIEW analytics.organisations WITH (security_barrier) AS
SELECT o.id, o.name, o.street, o.postal_code, o.city, o.region, o.country, o.size, o.industry, o.custom, o.owner_id,
       o.merged_into, o.created_at, o.created_by_kind, o.created_by_id, o.deleted_at
FROM public.organisations o;
COMMENT ON VIEW analytics.organisations IS 'Every organisation of the workspace, deleted and merged ones too (deleted_at, merged_into).';

CREATE VIEW analytics.relationships WITH (security_barrier) AS
SELECT r.id, r.business_line_id, r.person_id, r.organisation_id, r.status, r.contact_basis, r.owner_id, r.tags, r.custom,
       r.created_at, r.created_by_kind, r.created_by_id, r.deleted_at
FROM public.relationships r
WHERE app_line_visible(r.business_line_id);
COMMENT ON VIEW analytics.relationships IS 'The relationships of the lines you may see, of a person or an organisation (one of the two), deleted ones too.';

CREATE VIEW analytics.leads WITH (security_barrier) AS
SELECT l.id, l.business_line_id, l.title, l.source, l.status, l.target_pipeline_id, l.person_id, l.organisation_id,
       l.product_id, l.owner_id, l.score, l.score_by_kind, l.score_by_id, l.pql_rule_ids, l.pql_score, l.disqualify_reason,
       l.disqualify_note, l.converted_deal_id, l.attribution, l.consent, l.tags, l.custom, l.created_at, l.created_by_kind,
       l.created_by_id, l.updated_at, l.deleted_at
FROM public.leads l
WHERE app_line_visible(l.business_line_id);
COMMENT ON VIEW analytics.leads IS 'The leads of the lines you may see, deleted ones too.';

CREATE VIEW analytics.signals WITH (security_barrier) AS
SELECT s.id, s.product_id, p.business_line_id, s.person_id, s.lead_id, s.type, s.properties, s.occurred_at, s.received_at
FROM public.signals s
JOIN public.products p ON p.workspace_id = s.workspace_id AND p.id = s.product_id
WHERE app_line_visible(p.business_line_id);
COMMENT ON VIEW analytics.signals IS 'The product signals of the products of the lines you may see; properties are what the product sent.';

CREATE VIEW analytics.activities WITH (security_barrier) AS
SELECT a.id, a.type, a.subject, a.due_date, a.due_at, a.duration_minutes, a.assignee_id, a.done_at, a.done_by_kind,
       a.done_by_id, a.deal_id, a.lead_id, a.person_id, a.organisation_id, a.business_line_id, a.direction, a.body,
       a.created_at, a.created_by_kind, a.created_by_id, a.deleted_at
FROM public.activities a
WHERE a.business_line_id IS NULL OR app_line_visible(a.business_line_id);
COMMENT ON VIEW analytics.activities IS 'The activities you may see: those of a deal or lead of a line you may see (business_line_id), and those of people and organisations only (no line); deleted ones too. due_date for a day, due_at for a time.';

CREATE VIEW analytics.notes WITH (security_barrier) AS
SELECT n.id, n.body, n.pinned, n.deal_id, n.lead_id, n.person_id, n.organisation_id, n.business_line_id, n.author_kind,
       n.author_id, n.created_at, n.edited_at, n.deleted_at
FROM public.notes n
WHERE n.business_line_id IS NULL OR app_line_visible(n.business_line_id);
COMMENT ON VIEW analytics.notes IS 'The notes you may see, as for activities; deleted ones too.';

CREATE VIEW analytics.prospect_lists WITH (security_barrier) AS
SELECT l.id, l.business_line_id, l.name, l.description, l.channel, l.owner_id, l.created_at, l.created_by_kind,
       l.created_by_id, l.archived_at
FROM public.prospect_lists l
WHERE app_line_visible(l.business_line_id);
COMMENT ON VIEW analytics.prospect_lists IS 'The prospect lists of the lines you may see, archived ones too.';

CREATE VIEW analytics.prospect_list_members WITH (security_barrier) AS
SELECT m.id, m.list_id, l.business_line_id, m.person_id, m.organisation_id, m.status, m.excluded_reason, m.added_by_kind,
       m.added_by_id, m.added_at, m.status_changed_at
FROM public.prospect_list_members m
JOIN public.prospect_lists l ON l.workspace_id = m.workspace_id AND l.id = m.list_id
WHERE app_line_visible(l.business_line_id);
COMMENT ON VIEW analytics.prospect_list_members IS 'The members of the prospect lists you may see, each a person or an organisation.';

CREATE VIEW analytics.events WITH (security_barrier) AS
SELECT e.id, e.command, e.actor_kind, e.actor_id, e.approved_by, e.entities, e.occurred_at,
       coalesce((SELECT array_agg(el.business_line_id ORDER BY el.business_line_id) FROM public.event_lines el
                 WHERE el.workspace_id = e.workspace_id AND el.event_id = e.id), '{}') AS business_lines
FROM public.events e
WHERE NOT EXISTS (SELECT FROM public.event_lines el
                  WHERE el.workspace_id = e.workspace_id AND el.event_id = e.id AND NOT app_line_visible(el.business_line_id));
COMMENT ON VIEW analytics.events IS 'The event log: each command that ran, who ran it (actor_kind, actor_id), who approved it, the records it named (entities) and its lines; never its arguments. An event naming a line you may not see is left out.';

CREATE VIEW analytics.proposals WITH (security_barrier) AS
SELECT p.id, p.agent_id, p.command, p.input, p.expected_version, p.rationale, p.business_lines, p.preview,
       CASE WHEN p.status = 'pending' AND p.expires_at <= now() THEN 'expired' ELSE p.status END AS status,
       p.created_at, p.expires_at, p.decided_by, p.decided_at, p.reject_reason, p.event_id, p.insight_id
FROM public.proposals p
WHERE NOT EXISTS (SELECT FROM unnest(p.business_lines) AS l (id) WHERE NOT app_line_visible(l.id));
COMMENT ON VIEW analytics.proposals IS 'The agents'' proposals whose lines you may all see; status pending, approved, rejected or expired (pending past expires_at).';

CREATE VIEW analytics.insights WITH (security_barrier) AS
SELECT i.id, i.agent_id, i.title, i.body, i.scope_type, i.scope_id, i.business_lines, i.severity, i.suggestions, i.status,
       i.decided_by, i.decided_at, i.created_at
FROM public.insights i
WHERE NOT EXISTS (SELECT FROM unnest(i.business_lines) AS l (id) WHERE NOT app_line_visible(l.id));
COMMENT ON VIEW analytics.insights IS 'The agents'' insights whose lines you may all see.';

-- The rules (keys) that deny an outreach to the person in the line on the channel, given the
-- person's jurisdiction candidates, each once in outreach_decide's order (the set's rules by position,
-- then the workspace's by key): for the eligibility view. The standings are the person's relationship
-- in use with the line; without one, those of the organisations in use they are linked to; without any,
-- cold and prospect (R-3.14.2); the rules are those that deny any standing. A function called from a
-- view runs as the reader, and this reads tables crm_query may not: it runs as the owner instead (held
-- to row-level security like the views, so in the transaction's workspace only), with a fixed search
-- path. crm_query cannot name it (no USAGE on public), only read it through the view.
-- +goose StatementBegin
CREATE FUNCTION app_outreach_rules(person uuid, line uuid, channel text, countries text[]) RETURNS text[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = public, pg_temp
AS $$
    WITH own AS (
        SELECT r.contact_basis AS basis, r.status FROM relationships r
        WHERE r.person_id = $1 AND r.business_line_id = $2 AND r.deleted_at IS NULL
    ), via AS (
        SELECT r.contact_basis AS basis, r.status FROM person_organisations po
        JOIN organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id
        JOIN relationships r ON r.workspace_id = po.workspace_id AND r.organisation_id = po.organisation_id
        WHERE po.person_id = $1 AND o.deleted_at IS NULL AND r.business_line_id = $2 AND r.deleted_at IS NULL
    ), standings AS (
        SELECT basis, status FROM own
        UNION ALL
        SELECT basis, status FROM via WHERE NOT EXISTS (SELECT FROM own)
        UNION ALL
        SELECT 'cold', 'prospect' WHERE NOT EXISTS (SELECT FROM own) AND NOT EXISTS (SELECT FROM via)
    ), denials AS (
        SELECT DISTINCT d.rule, d.source, d.position
        FROM standings s CROSS JOIN LATERAL outreach_decide(coalesce($4, '{}'), $3, s.basis, s.status) AS d
    )
    SELECT coalesce(array_agg(rule ORDER BY source, position, lower(rule)), '{}') FROM denials
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_outreach_rules(uuid, uuid, text, text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_outreach_rules(uuid, uuid, text, text[]) TO crm_query;

-- Outreach eligibility: for each person in use, line in use the reader may see, and channel, the rules
-- (outreach_decide) that deny an outreach, from the same facts outreach.Collect reads (R-3.14.2): the
-- jurisdiction candidates are the person's country and those of the organisations in use they are
-- linked to; when none is known, the countries their email addresses' TLDs hint at; when still none,
-- none (unknown). The standings are the person's relationship in use with the line; without one, those
-- of the organisations in use they are linked to; without any, cold and prospect. The rules are those
-- of any standing, each once, in outreach_decide's order. TestEligibilityViewAgreesWithTheRules pins
-- this to outreach.Check.
CREATE VIEW analytics.outreach_eligibility WITH (security_barrier) AS
SELECT p.id AS person_id, l.id AS business_line_id, ch.channel,
       cardinality(d.rules) = 0 AS allowed, d.rules, c.countries, c.country_source
FROM public.people p
CROSS JOIN public.business_lines l
CROSS JOIN unnest(ARRAY['email', 'phone', 'linkedin', 'sms']) AS ch (channel)
CROSS JOIN LATERAL (
    SELECT coalesce(k.known, h.hinted, '{}'::text[]) AS countries,
           CASE WHEN k.known IS NOT NULL THEN 'record' WHEN h.hinted IS NOT NULL THEN 'email_domain' ELSE 'unknown' END AS country_source
    FROM (SELECT array_agg(DISTINCT x.country ORDER BY x.country) AS known
          FROM (SELECT own.country FROM unnest(ARRAY[p.country]) AS own (country) WHERE own.country <> ''
                UNION
                SELECT o.country FROM public.person_organisations po
                JOIN public.organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id
                WHERE po.workspace_id = p.workspace_id AND po.person_id = p.id AND o.deleted_at IS NULL AND o.country <> '') x) k
    CROSS JOIN (SELECT array_agg(DISTINCT t.country ORDER BY t.country) AS hinted
                FROM public.person_emails e
                JOIN public.country_tlds t ON t.tld = substring(e.email FROM '\.([a-z0-9-]+)$')
                WHERE e.workspace_id = p.workspace_id AND e.person_id = p.id AND t.country IS NOT NULL) h
) c
CROSS JOIN LATERAL (SELECT public.app_outreach_rules(p.id, l.id, ch.channel, c.countries) AS rules) d
WHERE p.deleted_at IS NULL AND l.archived_at IS NULL AND app_line_visible(l.id);
COMMENT ON VIEW analytics.outreach_eligibility IS 'For each person (not deleted), line you may see (not archived) and channel (email, phone, linkedin, sms): whether the outreach rules allow an outreach, the rules that deny it (rules, by key), and the jurisdiction candidates they decided on (countries; country_source record, email_domain or unknown). Filter by person_id: the whole view decides every person in every line.';

GRANT SELECT ON ALL TABLES IN SCHEMA analytics TO crm_query;
