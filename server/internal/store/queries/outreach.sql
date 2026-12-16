-- Outreach rules (docs/SPEC.md §3.14): package server/internal/outreach.

-- name: OutreachDecide :many
-- The rules that deny an outreach to the jurisdiction candidates on the channel, for the basis and
-- status: none, allowed (outreach_decide, migration 25).
SELECT d.rule::text AS rule, d.jurisdiction::text AS jurisdiction, coalesce(d.country, '')::text AS country,
       d.overridable::boolean AS overridable, d.permanent::boolean AS permanent, d.explanation::text AS explanation,
       d.source::integer AS source, d.position::integer AS position
FROM outreach_decide(@countries::text[], @channel::text, @basis::text, @status::text) AS d;

-- The facts the outreach rules decide on (outreach.Collect), read for a set of people or
-- organisations at once, so a prospect list's page of members costs a few queries, not a few per member.

-- name: OutreachPeopleCountries :many
-- The people in use among the ids: each one's own country ('' when not known) and the known countries
-- of the organisations in use they are linked to, each once, in order.
SELECT p.id, p.country,
       coalesce(
           (SELECT array_agg(DISTINCT o.country ORDER BY o.country)
            FROM person_organisations po
            JOIN organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id
            WHERE po.workspace_id = p.workspace_id AND po.person_id = p.id
              AND o.deleted_at IS NULL AND o.country <> ''),
           '{}')::text[] AS organisation_countries
FROM people p
WHERE p.workspace_id = @workspace_id AND p.id = ANY(sqlc.arg(ids)::uuid[]) AND p.deleted_at IS NULL;

-- name: OutreachOrganisationsCountries :many
-- The organisations in use among the ids: each one's country ('' when not known).
SELECT o.id, o.country FROM organisations o
WHERE o.workspace_id = @workspace_id AND o.id = ANY(sqlc.arg(ids)::uuid[]) AND o.deleted_at IS NULL;

-- name: OutreachPeopleEmailHints :many
-- The countries the TLDs of each person's email addresses hint at, each once per person, in order.
SELECT DISTINCT e.person_id, t.country::text AS country
FROM person_emails e
JOIN country_tlds t ON t.tld = substring(e.email FROM '\.([a-z0-9-]+)$')
WHERE e.workspace_id = @workspace_id AND e.person_id = ANY(sqlc.arg(ids)::uuid[]) AND t.country IS NOT NULL
ORDER BY 1, 2;

-- name: OutreachOrganisationsDomainHints :many
-- The countries the TLDs of each organisation's web domains hint at, each once per organisation, in order.
SELECT DISTINCT d.organisation_id, t.country::text AS country
FROM organisation_domains d
JOIN country_tlds t ON t.tld = substring(d.domain FROM '\.([a-z0-9-]+)$')
WHERE d.workspace_id = @workspace_id AND d.organisation_id = ANY(sqlc.arg(ids)::uuid[]) AND t.country IS NOT NULL
ORDER BY 1, 2;

-- name: OutreachPeopleStandings :many
-- Each person's relationship in use with the line (at most one each).
SELECT r.person_id::uuid AS person_id, r.contact_basis, r.status FROM relationships r
WHERE r.workspace_id = @workspace_id AND r.person_id = ANY(sqlc.arg(ids)::uuid[]) AND r.business_line_id = @business_line_id
  AND r.deleted_at IS NULL;

-- name: OutreachLinkedOrganisationStandings :many
-- The relationships in use with the line of the organisations in use each person is linked to, by
-- person, then organisation.
SELECT po.person_id, r.contact_basis, r.status, r.organisation_id::uuid AS organisation_id
FROM person_organisations po
JOIN organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id AND o.deleted_at IS NULL
JOIN relationships r ON r.workspace_id = po.workspace_id AND r.organisation_id = po.organisation_id
WHERE po.workspace_id = @workspace_id AND po.person_id = ANY(sqlc.arg(ids)::uuid[]) AND r.business_line_id = @business_line_id
  AND r.deleted_at IS NULL
ORDER BY po.person_id, r.organisation_id;

-- name: OutreachOrganisationsStandings :many
-- Each organisation's relationship in use with the line (at most one each).
SELECT r.organisation_id::uuid AS organisation_id, r.contact_basis, r.status FROM relationships r
WHERE r.workspace_id = @workspace_id AND r.organisation_id = ANY(sqlc.arg(ids)::uuid[]) AND r.business_line_id = @business_line_id
  AND r.deleted_at IS NULL;

-- name: OutreachBusinessLineExists :one
SELECT EXISTS (SELECT FROM business_lines WHERE workspace_id = @workspace_id AND id = @id);

-- name: OutreachRuleSet :one
-- The rule set the workspace uses: its own setting, else the newest version of 'default'
-- (outreach_rule_set, migration 25, which outreach_decide decides by).
SELECT rs.* FROM outreach_rule_sets rs
JOIN outreach_rule_set() s ON rs.key = s.key AND rs.version = s.version;

-- name: ListOutreachRules :many
-- The rules of a rule set, by position.
SELECT * FROM outreach_rules
WHERE rule_set = @rule_set AND version = @version
ORDER BY position;

-- name: OutreachSeededKeyExists :one
-- Whether a rule the CRM ships, of any set and version, has the key, whatever its case.
SELECT EXISTS (SELECT FROM outreach_rules WHERE lower(key) = lower(@key));

-- name: SetOutreachRuleSet :exec
INSERT INTO outreach_settings (workspace_id, rule_set, version)
VALUES (@workspace_id, @rule_set, @version);

-- name: ListOutreachVerifiedCountries :many
SELECT * FROM outreach_verified_countries
WHERE workspace_id = @workspace_id
ORDER BY country;

-- name: InsertOutreachVerifiedCountry :one
INSERT INTO outreach_verified_countries (workspace_id, id, country, note, verified_by_kind, verified_by_id)
VALUES (@workspace_id, @id, @country, @note, @verified_by_kind, sqlc.narg(verified_by_id))
ON CONFLICT (workspace_id, country) DO NOTHING
RETURNING *;

-- name: DeleteOutreachVerifiedCountry :one
DELETE FROM outreach_verified_countries
WHERE workspace_id = @workspace_id AND country = @country
RETURNING *;

-- name: ListOutreachWorkspaceRules :many
SELECT * FROM outreach_workspace_rules
WHERE workspace_id = @workspace_id
ORDER BY lower(key), id;

-- name: InsertOutreachWorkspaceRule :one
INSERT INTO outreach_workspace_rules (workspace_id, id, key, countries, channels, bases, explanation, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @key, sqlc.narg(countries)::text[], sqlc.narg(channels)::text[], sqlc.narg(bases)::text[],
        @explanation, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: DeleteOutreachWorkspaceRule :one
DELETE FROM outreach_workspace_rules
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: InsertOutreachDraft :one
INSERT INTO outreach_drafts (workspace_id, id, business_line_id, person_id, organisation_id, list_id, channel, subject, body,
                             created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @business_line_id, sqlc.narg(person_id), sqlc.narg(organisation_id), sqlc.narg(list_id), @channel,
        @subject, @body, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: LockOutreachDraft :one
SELECT * FROM outreach_drafts
WHERE workspace_id = @workspace_id AND id = @id
FOR UPDATE;

-- name: DecideOutreachDraft :one
-- A draft sent (with the touch it logged) or discarded: a new version.
UPDATE outreach_drafts
SET status = @status, decided_by_kind = @decided_by_kind, decided_by_id = sqlc.narg(decided_by_id), decided_at = now(),
    activity_id = sqlc.narg(activity_id), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id AND status = 'draft'
RETURNING *;

-- name: ListOutreachDrafts :many
-- One page of the drafts of the lines the reader may see, newest first, after the cursor (an id; the
-- first page passes none), filtered by line, person, organisation, list and status when given.
SELECT * FROM outreach_drafts d
WHERE d.workspace_id = @workspace_id
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR d.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(person_id)::uuid IS NULL OR d.person_id = sqlc.narg(person_id))
  AND (sqlc.narg(organisation_id)::uuid IS NULL OR d.organisation_id = sqlc.narg(organisation_id))
  AND (sqlc.narg(list_id)::uuid IS NULL OR d.list_id = sqlc.narg(list_id))
  AND (sqlc.narg(status)::text IS NULL OR d.status = sqlc.narg(status))
  AND (sqlc.narg(after_id)::uuid IS NULL OR d.id < sqlc.narg(after_id))
ORDER BY d.id DESC
LIMIT @row_limit;
