-- CSV imports (migration 20; package server/internal/csvimport).

-- name: CreateImport :one
-- created_at: a dated run's time (command.Tx.DatedAt), else the transaction's; the app role cannot move it after.
INSERT INTO imports (
    workspace_id, id, kind, business_line_id, file_name, content, content_sha256, size_bytes, encoding, delimiter,
    header, row_count, created_by_kind, created_by_id, created_at, updated_at, expires_at)
VALUES (
    @workspace_id, @id, @kind, sqlc.narg(business_line_id), @file_name, @content, @content_sha256, @size_bytes, @encoding,
    @delimiter, @header, @row_count, @created_by_kind, sqlc.narg(created_by_id), coalesce(sqlc.narg(created_at), now()),
    coalesce(sqlc.narg(created_at), now()), @expires_at)
RETURNING workspace_id, id, kind, business_line_id, file_name, content_sha256, size_bytes, encoding, delimiter, header,
    row_count, status, result, created_by_kind, created_by_id, created_at, expires_at, updated_at, version;

-- name: ExpireImports :execrows
-- The lazy expiry (when the workspace uploads its next import): the uploads past their expiry lose their
-- content.
UPDATE imports SET content = NULL, status = 'expired', updated_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND status = 'uploaded' AND expires_at <= @now;

-- name: GetImport :one
-- An import without its content.
SELECT workspace_id, id, kind, business_line_id, file_name, content_sha256, size_bytes, encoding, delimiter, header,
    row_count, status, result, created_by_kind, created_by_id, created_at, expires_at, updated_at, version
FROM imports
WHERE workspace_id = @workspace_id AND id = @id;

-- name: GetImportContent :one
-- An import's content: none once it ran, was discarded or expired.
SELECT content FROM imports
WHERE workspace_id = @workspace_id AND id = @id;

-- name: LockImport :one
-- An import with its content, locked until the transaction ends: a run or a discard holds it, so two
-- runs of one import take turns and the second finds it done.
SELECT workspace_id, id, kind, business_line_id, file_name, content, content_sha256, size_bytes, encoding, delimiter, header,
    row_count, status, result, created_by_kind, created_by_id, created_at, expires_at, updated_at, version
FROM imports
WHERE workspace_id = @workspace_id AND id = @id
FOR UPDATE;

-- name: FinishImport :one
-- An import that ran: its content gone, what it did kept.
UPDATE imports SET content = NULL, status = 'done', result = @result, updated_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING workspace_id, id, kind, business_line_id, file_name, content_sha256, size_bytes, encoding, delimiter, header,
    row_count, status, result, created_by_kind, created_by_id, created_at, expires_at, updated_at, version;

-- name: CloseImport :one
-- An upload discarded (status discarded) or found expired (status expired): its content gone.
UPDATE imports SET content = NULL, status = @status, updated_at = now(), version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING workspace_id, id, kind, business_line_id, file_name, content_sha256, size_bytes, encoding, delimiter, header,
    row_count, status, result, created_by_kind, created_by_id, created_at, expires_at, updated_at, version;

-- name: ListImports :many
-- The newest imports of the workspace the reader may see: those of no line, and those of a line they may
-- work in.
SELECT workspace_id, id, kind, business_line_id, file_name, content_sha256, size_bytes, encoding, delimiter, header,
    row_count, status, result, created_by_kind, created_by_id, created_at, expires_at, updated_at, version
FROM imports
WHERE workspace_id = @workspace_id
  AND (business_line_id IS NULL OR @all_lines::boolean OR business_line_id = ANY (@lines::uuid[]))
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: ImportPeopleByEmails :many
-- The people (deleted ones included) holding any of the addresses, with what an import fills: their
-- phone numbers and the organisations they work for (which is their main one is read again under the
-- person's lock when a link is applied).
SELECT e.email, p.id, p.name, p.title, p.country, p.custom, p.deleted_at,
    COALESCE((SELECT array_agg(ph.number ORDER BY ph.position) FROM person_phones ph
              WHERE ph.workspace_id = p.workspace_id AND ph.person_id = p.id), '{}')::text[] AS phones,
    COALESCE((SELECT array_agg(po.organisation_id ORDER BY po.organisation_id) FROM person_organisations po
              WHERE po.workspace_id = p.workspace_id AND po.person_id = p.id), '{}')::uuid[] AS organisation_ids
FROM person_emails e JOIN people p ON p.workspace_id = e.workspace_id AND p.id = e.person_id
WHERE e.workspace_id = @workspace_id AND e.email = ANY (@emails::text[]);

-- name: ImportOrganisationsByDomains :many
-- The organisations (deleted ones included) holding any of the domains.
SELECT d.domain, o.id, o.name, o.country, o.custom, o.deleted_at
FROM organisation_domains d JOIN organisations o ON o.workspace_id = d.workspace_id AND o.id = d.organisation_id
WHERE d.workspace_id = @workspace_id AND d.domain = ANY (@domains::text[]);

-- name: ImportRelationships :many
-- The relationships in use with the line of any of the people and organisations.
SELECT id, person_id, organisation_id, status, contact_basis, tags FROM relationships
WHERE workspace_id = @workspace_id AND business_line_id = @business_line_id AND deleted_at IS NULL
  AND (person_id = ANY (@person_ids::uuid[]) OR organisation_id = ANY (@organisation_ids::uuid[]));

-- name: ImportOpenLeads :many
-- The open leads (new or qualified, not deleted) in the line of any of the people, and of any of the
-- organisations that have no person.
SELECT person_id, organisation_id FROM leads
WHERE workspace_id = @workspace_id AND business_line_id = @business_line_id AND status IN ('new', 'qualified')
  AND deleted_at IS NULL
  AND (person_id = ANY (@person_ids::uuid[]) OR (person_id IS NULL AND organisation_id = ANY (@organisation_ids::uuid[])));

-- name: CreateImportedLead :one
-- A lead import.run opens: source import, with the score the file gives (set by the importer).
INSERT INTO leads (
    workspace_id, id, business_line_id, title, source, person_id, organisation_id, owner_id, score, score_by_kind,
    score_by_id, tags, custom, created_by_kind, created_by_id)
VALUES (
    @workspace_id, @id, @business_line_id, @title, 'import', sqlc.narg(person_id), sqlc.narg(organisation_id),
    sqlc.narg(owner_id), sqlc.narg(score), sqlc.narg(score_by_kind), sqlc.narg(score_by_id), @tags, @custom,
    @created_by_kind, sqlc.narg(created_by_id))
RETURNING id;

-- name: SetRelationshipTags :one
-- The tags of a relationship an import adds tags to; its status, basis, owner and custom values stay.
UPDATE relationships SET tags = @tags, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id AND deleted_at IS NULL
RETURNING id;
