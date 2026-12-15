-- ProspectLists and logged touches (docs/SPEC.md §3.11): package server/internal/prospect.

-- name: CreateProspectList :one
INSERT INTO prospect_lists (workspace_id, id, business_line_id, name, description, channel, owner_id, created_by_kind, created_by_id)
VALUES (@workspace_id, @id, @business_line_id, @name, @description, @channel, sqlc.narg(owner_id), @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: GetProspectList :one
SELECT * FROM prospect_lists
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockProspectList :one
-- The list, locked until the transaction ends: its fields, its archive state and its members change
-- under this lock only.
SELECT * FROM prospect_lists
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateProspectList :one
UPDATE prospect_lists
SET name = @name, description = @description, channel = @channel, owner_id = sqlc.narg(owner_id), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetProspectListArchived :one
UPDATE prospect_lists
SET archived_at = CASE WHEN @archived::boolean THEN now() END, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListProspectLists :many
-- The lists of the lines the reader may see (of one line when business_line_id is given), archived ones
-- only when asked for, by line and name whatever its case, each with its members counted by status.
SELECT l.*,
       count(m.id) FILTER (WHERE m.status = 'to_contact')::bigint AS to_contact,
       count(m.id) FILTER (WHERE m.status = 'contacted')::bigint AS contacted,
       count(m.id) FILTER (WHERE m.status = 'replied')::bigint AS replied,
       count(m.id) FILTER (WHERE m.status = 'converted')::bigint AS converted,
       count(m.id) FILTER (WHERE m.status = 'excluded')::bigint AS excluded
FROM prospect_lists l
LEFT JOIN prospect_list_members m ON m.workspace_id = l.workspace_id AND m.list_id = l.id
WHERE l.workspace_id = @workspace_id
  AND (@all_lines::boolean OR l.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR l.business_line_id = sqlc.narg(business_line_id))
  AND (@include_archived::boolean OR l.archived_at IS NULL)
GROUP BY l.workspace_id, l.id
ORDER BY l.business_line_id, lower(l.name), l.id;

-- name: SharePeopleByID :many
-- The people of the ids, share-locked (in id order, as merges lock people) until the transaction
-- ends, so none is deleted or merged while a list takes them.
SELECT id, deleted_at FROM people
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[])
ORDER BY id
FOR SHARE;

-- name: ShareOrganisationsByID :many
-- The organisations of the ids, share-locked in id order: SharePeopleByID for organisations.
SELECT id, deleted_at FROM organisations
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[])
ORDER BY id
FOR SHARE;

-- name: InsertProspectListPeople :many
-- Adds the people to the list, each with its new id; those on it already are left as they are and not
-- answered.
INSERT INTO prospect_list_members (workspace_id, id, list_id, person_id, added_by_kind, added_by_id)
SELECT @workspace_id::uuid, m.id, @list_id::uuid, p.person_id, @added_by_kind::text, sqlc.narg(added_by_id)::uuid
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS m (id, ord)
JOIN unnest(@person_ids::uuid[]) WITH ORDINALITY AS p (person_id, ord) ON p.ord = m.ord
ON CONFLICT DO NOTHING
RETURNING *;

-- name: InsertProspectListOrganisations :many
INSERT INTO prospect_list_members (workspace_id, id, list_id, organisation_id, added_by_kind, added_by_id)
SELECT @workspace_id::uuid, m.id, @list_id::uuid, o.organisation_id, @added_by_kind::text, sqlc.narg(added_by_id)::uuid
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS m (id, ord)
JOIN unnest(@organisation_ids::uuid[]) WITH ORDINALITY AS o (organisation_id, ord) ON o.ord = m.ord
ON CONFLICT DO NOTHING
RETURNING *;

-- name: LockProspectListMembers :many
-- The list's members of the ids, locked until the transaction ends, in id order (so two commands lock
-- them in the same order).
SELECT * FROM prospect_list_members
WHERE workspace_id = @workspace_id AND list_id = @list_id AND id = ANY (@ids::uuid[])
ORDER BY id
FOR UPDATE;

-- name: DeleteProspectListMembers :exec
DELETE FROM prospect_list_members
WHERE workspace_id = @workspace_id AND list_id = @list_id AND id = ANY (@ids::uuid[]);

-- name: SetProspectListMemberStatus :many
-- Sets the status (and the reason, for excluded) of the list's members of the ids that do not have it
-- already, answering those changed.
UPDATE prospect_list_members
SET status = @status, excluded_reason = sqlc.narg(excluded_reason), status_changed_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND list_id = @list_id AND id = ANY (@ids::uuid[])
  AND (status <> @status OR excluded_reason IS DISTINCT FROM sqlc.narg(excluded_reason))
RETURNING *;

-- name: LockProspectListMemberOf :one
-- The list's member who is the person or the organisation, locked until the transaction ends.
SELECT * FROM prospect_list_members
WHERE workspace_id = @workspace_id AND list_id = @list_id
  AND (person_id = sqlc.narg(person_id) OR organisation_id = sqlc.narg(organisation_id))
FOR UPDATE;

-- name: MarkProspectListMemberContacted :one
-- A touch moves a member who is to be contacted to contacted (docs/assumptions/inbound.md#a14); any
-- other status stays, and no row is answered.
UPDATE prospect_list_members
SET status = 'contacted', status_changed_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id AND status = 'to_contact'
RETURNING *;

-- name: ListProspectListMembers :many
-- One page of the list's members, in the order they were added, after the cursor (added_at, id). The
-- first page passes the cursor before every member (0001-01-01, the nil UUID): the cursor is never
-- optional, so even a generic plan binds it to prospect_list_members_list instead of filtering.
SELECT m.*,
       coalesce(p.name, o.name)::text AS name,
       (coalesce(p.deleted_at, o.deleted_at) IS NOT NULL)::boolean AS deleted
FROM prospect_list_members m
LEFT JOIN people p ON p.workspace_id = m.workspace_id AND p.id = m.person_id
LEFT JOIN organisations o ON o.workspace_id = m.workspace_id AND o.id = m.organisation_id
WHERE m.workspace_id = @workspace_id AND m.list_id = @list_id
  AND (m.added_at, m.id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY m.added_at, m.id
LIMIT @row_limit;

-- name: ListProspectListMembersOfStatus :many
-- The same page of the list's members of one status. A query of its own, not an optional filter, so
-- even a generic plan binds the status to prospect_list_members_list_status and reads no other
-- member (docs/SPEC.md R-3.11.5).
SELECT m.*,
       coalesce(p.name, o.name)::text AS name,
       (coalesce(p.deleted_at, o.deleted_at) IS NOT NULL)::boolean AS deleted
FROM prospect_list_members m
LEFT JOIN people p ON p.workspace_id = m.workspace_id AND p.id = m.person_id
LEFT JOIN organisations o ON o.workspace_id = m.workspace_id AND o.id = m.organisation_id
WHERE m.workspace_id = @workspace_id AND m.list_id = @list_id AND m.status = @status
  AND (m.added_at, m.id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY m.added_at, m.id
LIMIT @row_limit;

-- name: InsertActivityTypeIfNew :one
-- Registers one of the activity types logged touches take (linkedin, sms) unless the workspace has a
-- type with its key, or a type in use with its label (whatever its case): then no row is answered.
INSERT INTO activity_types (workspace_id, id, key, label, icon)
VALUES (@workspace_id, @id, @key, @label, @icon)
ON CONFLICT DO NOTHING
RETURNING *;

-- name: CreateTouchActivity :one
-- A logged touch: an activity of the channel's type, outbound, due and done when it happened.
INSERT INTO activities (
    workspace_id, id, type, subject, due_at, assignee_id, done_at, done_by_kind, done_by_id,
    person_id, organisation_id, body, created_by_kind, created_by_id, direction)
VALUES (
    @workspace_id, @id, @type, @subject, @occurred_at::timestamptz, sqlc.narg(assignee_id), @occurred_at::timestamptz,
    @created_by_kind::text, sqlc.narg(created_by_id)::uuid, sqlc.narg(person_id), sqlc.narg(organisation_id), @body,
    @created_by_kind::text, sqlc.narg(created_by_id)::uuid, 'outbound')
RETURNING *;
