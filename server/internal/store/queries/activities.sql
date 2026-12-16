-- Activity types, activities, notes and the timeline (docs/SPEC.md §3.7): package server/internal/activity,
-- but for NextActivities, which package server/internal/deal reads for a deal's next-activity flag
-- (R-3.6.11). TouchDealByActivity is the activity package's one write to deals (a completed activity
-- touches its deal, R-3.6.11); a change to the deals' touched_at rule is made there and in deals.sql.

-- Activity types

-- name: CreateActivityType :one
INSERT INTO activity_types (workspace_id, id, key, label, icon)
VALUES (@workspace_id, @id, @key, @label, @icon)
RETURNING *;

-- name: LockActivityType :one
-- The type, locked until the transaction ends: a command that changes it reads it here.
SELECT * FROM activity_types
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: ShareActivityTypeByKey :one
-- The type with the key, share-locked until the transaction ends, so it is not archived while an
-- activity takes it.
SELECT * FROM activity_types
WHERE workspace_id = @workspace_id AND key = @key
FOR SHARE;

-- name: UpdateActivityType :one
UPDATE activity_types SET label = @label, icon = @icon, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ArchiveActivityType :one
UPDATE activity_types SET archived_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: ListActivityTypes :many
-- The workspace's own types by label, whatever its case (docs/SPEC.md R-3.7.1); archived ones only
-- when asked for.
SELECT * FROM activity_types
WHERE workspace_id = @workspace_id AND (@include_archived::boolean OR archived_at IS NULL)
ORDER BY lower(label), label, id;

-- Activities

-- name: CreateActivity :one
INSERT INTO activities (
    workspace_id, id, type, subject, due_date, due_at, duration_minutes, assignee_id, done_at, done_by_kind, done_by_id,
    deal_id, lead_id, person_id, organisation_id, business_line_id, body, created_by_kind, created_by_id)
VALUES (
    @workspace_id, @id, @type, @subject, sqlc.narg(due_date), sqlc.narg(due_at), sqlc.narg(duration_minutes), sqlc.narg(assignee_id),
    CASE WHEN @done::boolean THEN now() END, CASE WHEN @done::boolean THEN @created_by_kind::text END,
    CASE WHEN @done::boolean THEN sqlc.narg(created_by_id)::uuid END,
    sqlc.narg(deal_id), sqlc.narg(lead_id), sqlc.narg(person_id), sqlc.narg(organisation_id), sqlc.narg(business_line_id), @body,
    @created_by_kind, sqlc.narg(created_by_id))
RETURNING *;

-- name: GetActivity :one
SELECT * FROM activities
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockActivity :one
-- The activity, locked until the transaction ends: a command that changes it reads it here.
SELECT * FROM activities
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateActivity :one
UPDATE activities SET type = @type, subject = @subject, due_date = sqlc.narg(due_date), due_at = sqlc.narg(due_at),
                      duration_minutes = sqlc.narg(duration_minutes), assignee_id = sqlc.narg(assignee_id), body = @body,
                      version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetActivityDone :one
-- Completes the activity (now, by the actor) or opens it again.
UPDATE activities SET done_at = CASE WHEN @done::boolean THEN now() END,
                      done_by_kind = CASE WHEN @done::boolean THEN @actor_kind::text END,
                      done_by_id = CASE WHEN @done::boolean THEN sqlc.narg(actor_id)::uuid END,
                      version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetActivityDeleted :one
-- Deletes the activity (now) or restores it.
UPDATE activities SET deleted_at = CASE WHEN @deleted::boolean THEN now() END, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: TouchDealByActivity :exec
-- A completed activity touches its deal (docs/SPEC.md §3.6, rotting): the deal's touched_at becomes
-- now unless it is later already. The deal keeps its version: nothing a person edits changed.
UPDATE deals SET touched_at = greatest(touched_at, now())
WHERE workspace_id = @workspace_id AND id = @id;

-- name: ListActivities :many
-- One page of the activities (not deleted) the reader may see, open and done, by when they are due,
-- after the cursor (due_key, id) when given. business_line keeps the line's and those of no line.
SELECT a.* FROM activities a
WHERE a.workspace_id = @workspace_id AND a.deleted_at IS NULL
  AND (a.business_line_id IS NULL OR @all_lines::boolean OR a.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR a.business_line_id IS NULL OR a.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR a.assignee_id = sqlc.narg(assignee_id))
  AND (sqlc.narg(deal_id)::uuid IS NULL OR a.deal_id = sqlc.narg(deal_id))
  AND (sqlc.narg(lead_id)::uuid IS NULL OR a.lead_id = sqlc.narg(lead_id))
  AND (sqlc.narg(person_id)::uuid IS NULL OR a.person_id = sqlc.narg(person_id))
  AND (sqlc.narg(organisation_id)::uuid IS NULL OR a.organisation_id = sqlc.narg(organisation_id))
  AND (sqlc.narg(after_key)::timestamptz IS NULL OR (a.due_key, a.id) > (sqlc.narg(after_key)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY a.due_key, a.id
LIMIT @row_limit;

-- name: ListOpenActivities :many
-- One page of the open activities (not deleted) the reader may see, by when they are due, after the
-- cursor (due_key, id) when given; the filters as ListActivities'. due keeps those overdue, due today
-- or later (`today` and `now` and `tomorrow`, the start of the next day, are the reader's), or every
-- open one ('open'). due_from and due_until (null: no bound) are a due_key range the caller
-- derives from the same moment that holds every activity of the due state, so a page reads the open
-- activities index from where the state begins rather than from the workspace's oldest activity; the
-- CASE keeps exactly the state's.
SELECT a.* FROM activities a
WHERE a.workspace_id = @workspace_id AND a.deleted_at IS NULL AND a.done_at IS NULL
  AND a.due_key >= coalesce(sqlc.narg(due_from)::timestamptz, '-infinity') AND a.due_key < coalesce(sqlc.narg(due_until)::timestamptz, 'infinity')
  AND (a.business_line_id IS NULL OR @all_lines::boolean OR a.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR a.business_line_id IS NULL OR a.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR a.assignee_id = sqlc.narg(assignee_id))
  AND (sqlc.narg(deal_id)::uuid IS NULL OR a.deal_id = sqlc.narg(deal_id))
  AND (sqlc.narg(lead_id)::uuid IS NULL OR a.lead_id = sqlc.narg(lead_id))
  AND (sqlc.narg(person_id)::uuid IS NULL OR a.person_id = sqlc.narg(person_id))
  AND (sqlc.narg(organisation_id)::uuid IS NULL OR a.organisation_id = sqlc.narg(organisation_id))
  AND CASE @due::text
        WHEN 'overdue' THEN a.due_date < @today::date OR a.due_at < @now::timestamptz
        WHEN 'today' THEN a.due_date = @today::date OR (a.due_at >= @now::timestamptz AND a.due_at < @tomorrow::timestamptz)
        WHEN 'upcoming' THEN a.due_date > @today::date OR a.due_at >= @tomorrow::timestamptz
        ELSE true
      END
  AND (sqlc.narg(after_key)::timestamptz IS NULL OR (a.due_key, a.id) > (sqlc.narg(after_key)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY a.due_key, a.id
LIMIT @row_limit;

-- name: ListDoneActivities :many
-- One page of the done activities (not deleted) the reader may see, the latest done first, after the
-- cursor (done_at, id) when given; the filters as ListActivities'.
SELECT a.* FROM activities a
WHERE a.workspace_id = @workspace_id AND a.deleted_at IS NULL AND a.done_at IS NOT NULL
  AND (a.business_line_id IS NULL OR @all_lines::boolean OR a.business_line_id = ANY (@lines::uuid[]))
  AND (sqlc.narg(business_line_id)::uuid IS NULL OR a.business_line_id IS NULL OR a.business_line_id = sqlc.narg(business_line_id))
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR a.assignee_id = sqlc.narg(assignee_id))
  AND (sqlc.narg(deal_id)::uuid IS NULL OR a.deal_id = sqlc.narg(deal_id))
  AND (sqlc.narg(lead_id)::uuid IS NULL OR a.lead_id = sqlc.narg(lead_id))
  AND (sqlc.narg(person_id)::uuid IS NULL OR a.person_id = sqlc.narg(person_id))
  AND (sqlc.narg(organisation_id)::uuid IS NULL OR a.organisation_id = sqlc.narg(organisation_id))
  AND (sqlc.narg(after_key)::timestamptz IS NULL OR (a.done_at, a.id) < (sqlc.narg(after_key)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY a.done_at DESC, a.id DESC
LIMIT @row_limit;

-- name: ActivitiesByIDs :many
SELECT * FROM activities
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: NextActivities :many
-- Per deal, its open activity (not deleted) due first.
SELECT DISTINCT ON (a.deal_id) a.* FROM activities a
WHERE a.workspace_id = @workspace_id AND a.deal_id = ANY (@deal_ids::uuid[]) AND a.done_at IS NULL AND a.deleted_at IS NULL
ORDER BY a.deal_id, a.due_key, a.id;

-- Notes

-- name: CreateNote :one
INSERT INTO notes (workspace_id, id, body, pinned, deal_id, lead_id, person_id, organisation_id, business_line_id, author_kind, author_id)
VALUES (@workspace_id, @id, @body, @pinned, sqlc.narg(deal_id), sqlc.narg(lead_id), sqlc.narg(person_id), sqlc.narg(organisation_id),
        sqlc.narg(business_line_id), @author_kind, sqlc.narg(author_id))
RETURNING *;

-- name: GetNote :one
SELECT * FROM notes
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockNote :one
-- The note, locked until the transaction ends: a command that changes it reads it here.
SELECT * FROM notes
WHERE workspace_id = @workspace_id AND id = @id
FOR NO KEY UPDATE;

-- name: UpdateNoteBody :one
UPDATE notes SET body = @body, edited_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: PinNote :one
UPDATE notes SET pinned = @pinned, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: SetNoteDeleted :one
-- Deletes the note (now) or restores it.
UPDATE notes SET deleted_at = CASE WHEN @deleted::boolean THEN now() END, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: NotesByIDs :many
SELECT * FROM notes
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- Timeline

-- name: TimelinePage :many
-- One page of a record's history, newest first, after the cursor (at, id) when given: its notes (not
-- deleted), its done activities (not deleted) and the events that name it, but for the activity and
-- note commands and touch.log (the activities and notes, and the activity a touch logged, show as
-- themselves). A note, an activity or an event of a line the reader may not see is left out.
-- entity_type is deal, lead, person or organisation.
SELECT t.kind, t.id, t.at FROM (
    SELECT 'note'::text AS kind, n.id, n.created_at AS at FROM notes n
    WHERE n.workspace_id = @workspace_id AND n.deleted_at IS NULL
      AND CASE @entity_type::text WHEN 'deal' THEN n.deal_id WHEN 'lead' THEN n.lead_id WHEN 'person' THEN n.person_id WHEN 'organisation' THEN n.organisation_id END = @entity_id::uuid
      AND (n.business_line_id IS NULL OR @all_lines::boolean OR n.business_line_id = ANY (@lines::uuid[]))
    UNION ALL
    SELECT 'activity'::text, a.id, a.done_at FROM activities a
    WHERE a.workspace_id = @workspace_id AND a.deleted_at IS NULL AND a.done_at IS NOT NULL
      AND CASE @entity_type::text WHEN 'deal' THEN a.deal_id WHEN 'lead' THEN a.lead_id WHEN 'person' THEN a.person_id WHEN 'organisation' THEN a.organisation_id END = @entity_id::uuid
      AND (a.business_line_id IS NULL OR @all_lines::boolean OR a.business_line_id = ANY (@lines::uuid[]))
    UNION ALL
    SELECT 'event'::text, e.id, e.occurred_at FROM events e
    WHERE e.workspace_id = @workspace_id
      AND e.entities @> jsonb_build_array(jsonb_build_object('type', @entity_type::text, 'id', @entity_id::uuid))
      AND e.command NOT LIKE 'activity.%' AND e.command NOT LIKE 'note.%' AND e.command <> 'touch.log'
      AND (@all_lines::boolean OR NOT EXISTS (
            SELECT FROM event_lines el
            WHERE el.workspace_id = e.workspace_id AND el.event_id = e.id AND NOT (el.business_line_id = ANY (@lines::uuid[]))))
) t
WHERE sqlc.narg(after_at)::timestamptz IS NULL OR (t.at, t.id) < (sqlc.narg(after_at)::timestamptz, sqlc.narg(after_id)::uuid)
ORDER BY t.at DESC, t.id DESC
LIMIT @row_limit;

-- name: PinnedNotes :many
-- A record's pinned notes (not deleted) that the reader may see, newest first.
SELECT n.* FROM notes n
WHERE n.workspace_id = @workspace_id AND n.deleted_at IS NULL AND n.pinned
  AND CASE @entity_type::text WHEN 'deal' THEN n.deal_id WHEN 'lead' THEN n.lead_id WHEN 'person' THEN n.person_id WHEN 'organisation' THEN n.organisation_id END = @entity_id::uuid
  AND (n.business_line_id IS NULL OR @all_lines::boolean OR n.business_line_id = ANY (@lines::uuid[]))
ORDER BY n.created_at DESC, n.id DESC
LIMIT @row_limit;

-- name: EventsByIDs :many
SELECT * FROM events
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: UserNames :many
-- The names of the users, for the attribution a timeline shows.
SELECT id, name FROM users
WHERE id = ANY (@ids::uuid[]);

-- name: RecordNames :many
-- The names of the people and organisations a timeline's events named, deleted or not.
SELECT 'person'::text AS type, id, name FROM people
WHERE people.workspace_id = @workspace_id AND people.id = ANY (@people::uuid[])
UNION ALL
SELECT 'organisation'::text AS type, id, name FROM organisations
WHERE organisations.workspace_id = @workspace_id AND organisations.id = ANY (@organisations::uuid[]);
