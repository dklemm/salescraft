-- People, organisations and relationships (docs/SPEC.md §3.3): package server/internal/contact.

-- name: LockContactKey :exec
-- Serialises the commands that claim one email address or domain in the workspace, until the
-- transaction ends: the dedupe lookup and the insert that follows see each other's work. Commands
-- take the keys of one write in sorted order, so two writes never wait on each other in a cycle.
SELECT pg_advisory_xact_lock(hashtextextended('contact:' || sqlc.arg(workspace_id)::uuid::text || ':' || sqlc.arg(key)::text, 0));

-- name: GetMemberAccess :one
-- The membership of a user in the workspace and its chosen lines: who may own a record (an owner is a
-- member; of a line record, one with access to the line).
SELECT m.all_lines,
       coalesce(array_agg(ml.business_line_id) FILTER (WHERE ml.business_line_id IS NOT NULL), '{}')::uuid[] AS lines
FROM memberships m
LEFT JOIN membership_lines ml ON ml.workspace_id = m.workspace_id AND ml.membership_id = m.id
WHERE m.workspace_id = @workspace_id AND m.user_id = @user_id
GROUP BY m.id, m.all_lines;

-- name: ShareBusinessLine :one
-- The business line, share-locked until the transaction ends: a command that adds to or changes a
-- record of the line reads it here, so the line is not archived meanwhile, while other such commands
-- go on.
SELECT * FROM business_lines
WHERE workspace_id = @workspace_id AND id = @id
FOR SHARE;

-- People

-- name: FindPeopleByEmails :many
-- The people (deleted ones included) that hold any of the addresses.
SELECT e.email, p.id, p.deleted_at
FROM person_emails e JOIN people p ON p.workspace_id = e.workspace_id AND p.id = e.person_id
WHERE e.workspace_id = @workspace_id AND e.email = ANY (@emails::text[]);

-- name: CreatePerson :one
INSERT INTO people (workspace_id, id, name, title, country, custom, owner_id, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @name, @title, @country, @custom, sqlc.narg(owner_id), @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: GetPerson :one
SELECT * FROM people
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockPerson :one
-- The person, locked until the transaction ends: a command that changes the person reads it here.
SELECT * FROM people
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: SharePerson :one
-- The person, share-locked until the transaction ends: a command that links a record to the person
-- reads it here, so the person is not deleted meanwhile.
SELECT * FROM people
WHERE workspace_id = @workspace_id AND id = @id
FOR SHARE;

-- name: UpdatePerson :one
UPDATE people SET name = @name, title = @title, country = @country, owner_id = sqlc.narg(owner_id), custom = @custom,
                  version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: TouchPerson :one
-- A new version of the person: their emails, phones or organisations changed.
UPDATE people SET version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetPersonDeleted :one
-- Deletes the person (now) or restores them.
UPDATE people SET deleted_at = CASE WHEN @deleted::boolean THEN now() END, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: InsertPersonEmails :exec
-- The person's addresses, in the order given.
INSERT INTO person_emails (workspace_id, person_id, email, position)
SELECT @workspace_id, @person_id, t.email, t.ord
FROM unnest(@emails::text[]) WITH ORDINALITY AS t (email, ord);

-- name: DeletePersonEmails :exec
DELETE FROM person_emails
WHERE workspace_id = @workspace_id AND person_id = @person_id;

-- name: InsertPersonPhones :exec
-- The person's phone numbers, in the order given, labels and numbers side by side.
INSERT INTO person_phones (workspace_id, person_id, position, label, number)
SELECT @workspace_id, @person_id, n.ord, l.label, n.number
FROM unnest(@numbers::text[]) WITH ORDINALITY AS n (number, ord)
JOIN unnest(@labels::text[]) WITH ORDINALITY AS l (label, ord) ON l.ord = n.ord;

-- name: DeletePersonPhones :exec
DELETE FROM person_phones
WHERE workspace_id = @workspace_id AND person_id = @person_id;

-- name: ListPersonEmails :many
SELECT person_id, email FROM person_emails
WHERE workspace_id = @workspace_id AND person_id = ANY (@person_ids::uuid[])
ORDER BY person_id, position;

-- name: ListPersonPhones :many
SELECT person_id, label, number FROM person_phones
WHERE workspace_id = @workspace_id AND person_id = ANY (@person_ids::uuid[])
ORDER BY person_id, position;

-- name: ListPersonOrganisations :many
-- The organisations (not deleted) the people work for: the main one first, then by when linked.
SELECT po.person_id, po.organisation_id, o.name, po.job_title, po.is_primary
FROM person_organisations po
JOIN organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id
WHERE po.workspace_id = @workspace_id AND po.person_id = ANY (@person_ids::uuid[]) AND o.deleted_at IS NULL
ORDER BY po.person_id, po.is_primary DESC, po.created_at, po.organisation_id;

-- name: CountPersonOrganisations :one
-- The organisations (not deleted) the person works for: a link to a deleted organisation is hidden, so
-- it does not stop the next link from becoming the person's main one (R-3.3.7, assumed).
SELECT count(*) FROM person_organisations po
JOIN organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id
WHERE po.workspace_id = @workspace_id AND po.person_id = @person_id AND o.deleted_at IS NULL;

-- name: ClearPrimaryOrganisation :exec
-- No organisation but the one given stays the person's main one.
UPDATE person_organisations SET is_primary = false
WHERE workspace_id = @workspace_id AND person_id = @person_id AND organisation_id <> @organisation_id AND is_primary;

-- name: GetPersonOrganisation :one
SELECT * FROM person_organisations
WHERE workspace_id = @workspace_id AND person_id = @person_id AND organisation_id = @organisation_id;

-- name: UpsertPersonOrganisation :one
INSERT INTO person_organisations (workspace_id, person_id, organisation_id, job_title, is_primary)
VALUES (@workspace_id, @person_id, @organisation_id, @job_title, @is_primary)
ON CONFLICT (workspace_id, person_id, organisation_id)
    DO UPDATE SET job_title = excluded.job_title, is_primary = excluded.is_primary
RETURNING *;

-- name: DeletePersonOrganisation :execrows
DELETE FROM person_organisations
WHERE workspace_id = @workspace_id AND person_id = @person_id AND organisation_id = @organisation_id;

-- name: ListPeople :many
-- One page of people by name, then id, after the cursor's (after_name, after_id) when given. q is an
-- ILIKE pattern matched against the name and the addresses. With by_relationship, only people with a
-- relationship in use in a line the reader may see, of the line and status when given.
SELECT p.* FROM people p
WHERE p.workspace_id = @workspace_id
  AND (@include_deleted::boolean OR p.deleted_at IS NULL)
  AND (sqlc.narg(owner_id)::uuid IS NULL OR p.owner_id = sqlc.narg(owner_id))
  AND (sqlc.narg(country)::text IS NULL OR p.country = sqlc.narg(country))
  AND (sqlc.narg(q)::text IS NULL OR p.name ILIKE sqlc.narg(q) OR EXISTS (
        SELECT FROM person_emails e
        WHERE e.workspace_id = p.workspace_id AND e.person_id = p.id AND e.email ILIKE sqlc.narg(q)))
  AND (NOT @by_relationship::boolean OR EXISTS (
        SELECT FROM relationships r
        WHERE r.workspace_id = p.workspace_id AND r.person_id = p.id AND r.deleted_at IS NULL
          AND (@all_lines::boolean OR r.business_line_id = ANY (@lines::uuid[]))
          AND (sqlc.narg(business_line_id)::uuid IS NULL OR r.business_line_id = sqlc.narg(business_line_id))
          AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status))))
  AND (sqlc.narg(after_name)::text IS NULL OR (lower(p.name), p.id) > (lower(sqlc.narg(after_name)), sqlc.narg(after_id)::uuid))
ORDER BY lower(p.name), p.id
LIMIT @row_limit;

-- name: LivePeople :many
-- Those of the ids that are people of the workspace and not deleted, share-locked (in id order) until
-- the transaction ends: a reference value naming one is written before a merge or delete of them reads
-- the references, or is refused after it (R-3.3.8). A command holding its own record takes these
-- after it, the reverse of a merge, so the two may deadlock; the command layer runs the aborted one
-- again (docs/decisions/2026-12-15-the-command-layer-runs-a-transaction-again-when-postgres-abo.md).
SELECT id FROM people
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]) AND deleted_at IS NULL
ORDER BY id
FOR SHARE;

-- Organisations

-- name: FindOrganisationsByDomains :many
-- The organisations (deleted ones included) that hold any of the domains.
SELECT d.domain, o.id, o.deleted_at
FROM organisation_domains d JOIN organisations o ON o.workspace_id = d.workspace_id AND o.id = d.organisation_id
WHERE d.workspace_id = @workspace_id AND d.domain = ANY (@domains::text[]);

-- name: CreateOrganisation :one
INSERT INTO organisations (workspace_id, id, name, street, postal_code, city, region, country, size, industry, custom, owner_id,
                           created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @name, @street, @postal_code, @city, @region, @country, @size, @industry, @custom, sqlc.narg(owner_id),
        @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: GetOrganisation :one
SELECT * FROM organisations
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockOrganisation :one
-- The organisation, locked until the transaction ends: a command that changes it reads it here.
SELECT * FROM organisations
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: ShareOrganisation :one
-- The organisation, share-locked until the transaction ends: a command that links a record to it
-- reads it here, so it is not deleted meanwhile.
SELECT * FROM organisations
WHERE workspace_id = @workspace_id AND id = @id
FOR SHARE;

-- name: UpdateOrganisation :one
UPDATE organisations SET name = @name, street = @street, postal_code = @postal_code, city = @city, region = @region,
                         country = @country, size = @size, industry = @industry, owner_id = sqlc.narg(owner_id),
                         custom = @custom, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: TouchOrganisation :one
-- A new version of the organisation: its domains changed.
UPDATE organisations SET version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetOrganisationDeleted :one
-- Deletes the organisation (now) or restores it.
UPDATE organisations SET deleted_at = CASE WHEN @deleted::boolean THEN now() END, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: InsertOrganisationDomains :exec
-- The organisation's domains, in the order given.
INSERT INTO organisation_domains (workspace_id, organisation_id, domain, position)
SELECT @workspace_id, @organisation_id, t.domain, t.ord
FROM unnest(@domains::text[]) WITH ORDINALITY AS t (domain, ord);

-- name: DeleteOrganisationDomains :exec
DELETE FROM organisation_domains
WHERE workspace_id = @workspace_id AND organisation_id = @organisation_id;

-- name: ListOrganisationDomains :many
SELECT organisation_id, domain FROM organisation_domains
WHERE workspace_id = @workspace_id AND organisation_id = ANY (@organisation_ids::uuid[])
ORDER BY organisation_id, position;

-- name: ListOrganisationPeople :many
-- The people (not deleted) who work for the organisation, by name, at most row_limit of them.
SELECT po.person_id, p.name, po.job_title, po.is_primary, p.version
FROM person_organisations po
JOIN people p ON p.workspace_id = po.workspace_id AND p.id = po.person_id
WHERE po.workspace_id = @workspace_id AND po.organisation_id = @organisation_id AND p.deleted_at IS NULL
ORDER BY lower(p.name), p.id
LIMIT @row_limit;

-- name: CountOrganisationPeople :one
SELECT count(*) FROM person_organisations po
JOIN people p ON p.workspace_id = po.workspace_id AND p.id = po.person_id
WHERE po.workspace_id = @workspace_id AND po.organisation_id = @organisation_id AND p.deleted_at IS NULL;

-- name: ListOrganisations :many
-- One page of organisations by name, then id, after the cursor's (after_name, after_id) when given.
-- q is an ILIKE pattern matched against the name and the domains. by_relationship as for ListPeople.
SELECT o.* FROM organisations o
WHERE o.workspace_id = @workspace_id
  AND (@include_deleted::boolean OR o.deleted_at IS NULL)
  AND (sqlc.narg(owner_id)::uuid IS NULL OR o.owner_id = sqlc.narg(owner_id))
  AND (sqlc.narg(country)::text IS NULL OR o.country = sqlc.narg(country))
  AND (sqlc.narg(q)::text IS NULL OR o.name ILIKE sqlc.narg(q) OR EXISTS (
        SELECT FROM organisation_domains d
        WHERE d.workspace_id = o.workspace_id AND d.organisation_id = o.id AND d.domain ILIKE sqlc.narg(q)))
  AND (NOT @by_relationship::boolean OR EXISTS (
        SELECT FROM relationships r
        WHERE r.workspace_id = o.workspace_id AND r.organisation_id = o.id AND r.deleted_at IS NULL
          AND (@all_lines::boolean OR r.business_line_id = ANY (@lines::uuid[]))
          AND (sqlc.narg(business_line_id)::uuid IS NULL OR r.business_line_id = sqlc.narg(business_line_id))
          AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status))))
  AND (sqlc.narg(after_name)::text IS NULL OR (lower(o.name), o.id) > (lower(sqlc.narg(after_name)), sqlc.narg(after_id)::uuid))
ORDER BY lower(o.name), o.id
LIMIT @row_limit;

-- name: LiveOrganisations :many
-- Those of the ids that are organisations of the workspace and not deleted, share-locked (in id order)
-- until the transaction ends, as LivePeople.
SELECT id FROM organisations
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]) AND deleted_at IS NULL
ORDER BY id
FOR SHARE;

-- Relationships

-- name: CreateRelationship :one
INSERT INTO relationships (workspace_id, id, business_line_id, person_id, organisation_id, status, contact_basis, owner_id, tags,
                           custom, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @business_line_id, sqlc.narg(person_id), sqlc.narg(organisation_id), @status, @contact_basis,
        sqlc.narg(owner_id), @tags, @custom, @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: FindPersonRelationship :one
-- The person's relationship in use with the line, if they have one (an index probe on
-- relationships_person_line).
SELECT * FROM relationships
WHERE workspace_id = @workspace_id AND person_id = @person_id AND business_line_id = @business_line_id
  AND deleted_at IS NULL;

-- name: FindOrganisationRelationship :one
-- The organisation's relationship in use with the line, if it has one (an index probe on
-- relationships_organisation_line).
SELECT * FROM relationships
WHERE workspace_id = @workspace_id AND organisation_id = @organisation_id AND business_line_id = @business_line_id
  AND deleted_at IS NULL;

-- name: GetRelationship :one
-- The relationship, unlocked, and whether its person or organisation is deleted: what a command reads
-- to learn the line to lock before LockRelationship.
SELECT sqlc.embed(r), (coalesce(p.deleted_at, o.deleted_at) IS NOT NULL)::boolean AS subject_deleted
FROM relationships r
LEFT JOIN people p ON p.workspace_id = r.workspace_id AND p.id = r.person_id
LEFT JOIN organisations o ON o.workspace_id = r.workspace_id AND o.id = r.organisation_id
WHERE r.workspace_id = @workspace_id AND r.id = @id;

-- name: LockRelationship :one
-- Commands lock the relationship's line (ShareBusinessLine) first, then the relationship.
SELECT * FROM relationships
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateRelationship :one
UPDATE relationships SET status = @status, contact_basis = @contact_basis, owner_id = sqlc.narg(owner_id), tags = @tags,
                         custom = @custom, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: DeleteRelationship :one
UPDATE relationships SET deleted_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListRelationshipsOf :many
-- The relationships in use of the people and organisations, in the lines the reader may see, by the
-- line's name.
SELECT r.* FROM relationships r
JOIN business_lines l ON l.workspace_id = r.workspace_id AND l.id = r.business_line_id
WHERE r.workspace_id = @workspace_id AND r.deleted_at IS NULL
  AND (r.person_id = ANY (@person_ids::uuid[]) OR r.organisation_id = ANY (@organisation_ids::uuid[]))
  AND (@all_lines::boolean OR r.business_line_id = ANY (@lines::uuid[]))
ORDER BY lower(l.name), r.business_line_id, r.id;
