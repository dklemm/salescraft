-- Merging two people or two organisations (docs/SPEC.md R-3.3.8): package server/internal/contact.
-- Every reference to the record merged away moves to the survivor in the merge's transaction.

-- name: MergeLinesOfPerson :many
-- The business lines of the records a merge changes because they name the person: their relationships
-- (deleted ones too), the deals they are on, their activities and notes of a deal or a lead, their
-- leads (deleted ones too) and the prospect lists they are on.
SELECT DISTINCT x.business_line_id FROM (
    SELECT r.business_line_id FROM relationships r WHERE r.workspace_id = @workspace_id AND r.person_id = @person_id
    UNION ALL
    SELECT d.business_line_id FROM deal_people dp
    JOIN deals d ON d.workspace_id = dp.workspace_id AND d.id = dp.deal_id
    WHERE dp.workspace_id = @workspace_id AND dp.person_id = @person_id
    UNION ALL
    SELECT a.business_line_id FROM activities a
    WHERE a.workspace_id = @workspace_id AND a.person_id = @person_id AND a.business_line_id IS NOT NULL
    UNION ALL
    SELECT n.business_line_id FROM notes n
    WHERE n.workspace_id = @workspace_id AND n.person_id = @person_id AND n.business_line_id IS NOT NULL
    UNION ALL
    SELECT l.business_line_id FROM leads l WHERE l.workspace_id = @workspace_id AND l.person_id = @person_id
    UNION ALL
    SELECT pl.business_line_id FROM prospect_list_members pm
    JOIN prospect_lists pl ON pl.workspace_id = pm.workspace_id AND pl.id = pm.list_id
    WHERE pm.workspace_id = @workspace_id AND pm.person_id = @person_id
) x;

-- name: MergeLinesOfOrganisation :many
-- The business lines of the records a merge changes because they name the organisation: its
-- relationships (deleted ones too), its deals, its activities and notes of a deal or a lead, its leads
-- (deleted ones too) and the prospect lists it is on.
SELECT DISTINCT x.business_line_id FROM (
    SELECT r.business_line_id FROM relationships r WHERE r.workspace_id = @workspace_id AND r.organisation_id = @organisation_id
    UNION ALL
    SELECT d.business_line_id FROM deals d WHERE d.workspace_id = @workspace_id AND d.organisation_id = @organisation_id
    UNION ALL
    SELECT a.business_line_id FROM activities a
    WHERE a.workspace_id = @workspace_id AND a.organisation_id = @organisation_id AND a.business_line_id IS NOT NULL
    UNION ALL
    SELECT n.business_line_id FROM notes n
    WHERE n.workspace_id = @workspace_id AND n.organisation_id = @organisation_id AND n.business_line_id IS NOT NULL
    UNION ALL
    SELECT l.business_line_id FROM leads l WHERE l.workspace_id = @workspace_id AND l.organisation_id = @organisation_id
    UNION ALL
    SELECT pl.business_line_id FROM prospect_list_members pm
    JOIN prospect_lists pl ON pl.workspace_id = pm.workspace_id AND pl.id = pm.list_id
    WHERE pm.workspace_id = @workspace_id AND pm.organisation_id = @organisation_id
) x;

-- name: RefFieldKeys :many
-- The keys of the workspace's reference fields of a type (person_ref or org_ref), archived ones too,
-- by the entity type they belong to.
SELECT entity_type, key FROM custom_field_defs
WHERE workspace_id = @workspace_id AND type = @type
ORDER BY entity_type, key;

-- name: CustomRefHolders :many
-- The records (but those in except_ids) whose custom value of one of the keys (by entity type) is the
-- reference ref, with the business line of a line record. A branch with no keys finds nothing, and a
-- record with none of the keys (?|) is not expanded (jsonb_each).
SELECT 'person'::text AS entity_type, p.id, NULL::uuid AS business_line_id FROM people p
WHERE cardinality(@person_keys::text[]) > 0 AND p.workspace_id = @workspace_id AND p.id <> ALL (@except_ids::uuid[])
  AND p.custom ?| @person_keys::text[] AND EXISTS (
    SELECT FROM jsonb_each(p.custom) e WHERE e.key = ANY (@person_keys::text[]) AND e.value = to_jsonb(CAST(@ref::uuid AS text)))
UNION ALL
SELECT 'organisation'::text, o.id, NULL::uuid FROM organisations o
WHERE cardinality(@organisation_keys::text[]) > 0 AND o.workspace_id = @workspace_id AND o.id <> ALL (@except_ids::uuid[])
  AND o.custom ?| @organisation_keys::text[] AND EXISTS (
    SELECT FROM jsonb_each(o.custom) e WHERE e.key = ANY (@organisation_keys::text[]) AND e.value = to_jsonb(CAST(@ref::uuid AS text)))
UNION ALL
SELECT 'relationship'::text, r.id, r.business_line_id FROM relationships r
WHERE cardinality(@relationship_keys::text[]) > 0 AND r.workspace_id = @workspace_id
  AND r.custom ?| @relationship_keys::text[] AND EXISTS (
    SELECT FROM jsonb_each(r.custom) e WHERE e.key = ANY (@relationship_keys::text[]) AND e.value = to_jsonb(CAST(@ref::uuid AS text)))
UNION ALL
SELECT 'deal'::text, d.id, d.business_line_id FROM deals d
WHERE cardinality(@deal_keys::text[]) > 0 AND d.workspace_id = @workspace_id
  AND d.custom ?| @deal_keys::text[] AND EXISTS (
    SELECT FROM jsonb_each(d.custom) e WHERE e.key = ANY (@deal_keys::text[]) AND e.value = to_jsonb(CAST(@ref::uuid AS text)))
ORDER BY 1, 2;

-- name: RewritePeopleRefs :exec
-- The people's custom values of the keys that name from_id name to_id instead (a new version each).
UPDATE people SET custom = app_rewrite_ref(custom, @keys::text[], @from_id::uuid, @to_id::uuid), version = version + 1
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: RewriteOrganisationRefs :exec
UPDATE organisations SET custom = app_rewrite_ref(custom, @keys::text[], @from_id::uuid, @to_id::uuid), version = version + 1
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: RewriteRelationshipRefs :exec
UPDATE relationships SET custom = app_rewrite_ref(custom, @keys::text[], @from_id::uuid, @to_id::uuid), version = version + 1
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: RewriteDealRefs :exec
UPDATE deals SET custom = app_rewrite_ref(custom, @keys::text[], @from_id::uuid, @to_id::uuid), version = version + 1
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: PersonRelationships :many
-- Every relationship of the person, deleted ones too (relationships_person serves it).
SELECT * FROM relationships
WHERE workspace_id = @workspace_id AND person_id = @person_id::uuid
ORDER BY id
FOR NO KEY UPDATE;

-- name: OrganisationRelationships :many
-- Every relationship of the organisation, deleted ones too (relationships_organisation serves it).
SELECT * FROM relationships
WHERE workspace_id = @workspace_id AND organisation_id = @organisation_id::uuid
ORDER BY id
FOR NO KEY UPDATE;

-- name: MoveRelationship :one
-- Gives the relationship to another person or organisation; retire deletes it too (the merged
-- record's relationship with a line the survivor also has one with).
UPDATE relationships SET person_id = sqlc.narg(person_id), organisation_id = sqlc.narg(organisation_id),
                         deleted_at = CASE WHEN @retire::boolean THEN coalesce(deleted_at, now()) ELSE deleted_at END,
                         version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: MovePersonEmails :many
-- The merged person's addresses become the survivor's, after theirs, in their order.
UPDATE person_emails SET person_id = @to_id::uuid,
                         position = position + (SELECT coalesce(max(s.position), 0) FROM person_emails s
                                                WHERE s.workspace_id = @workspace_id AND s.person_id = @to_id::uuid)
WHERE workspace_id = @workspace_id AND person_id = @from_id::uuid
RETURNING email;

-- name: DropRepeatedPhones :exec
-- The merged person's phone numbers the survivor has already.
DELETE FROM person_phones m
WHERE m.workspace_id = @workspace_id AND m.person_id = @from_id::uuid AND EXISTS (
    SELECT FROM person_phones s WHERE s.workspace_id = @workspace_id AND s.person_id = @to_id::uuid AND s.number = m.number);

-- name: MovePersonPhones :many
-- The merged person's other phone numbers become the survivor's, after theirs, in their order.
UPDATE person_phones SET person_id = @to_id::uuid,
                         position = position + (SELECT coalesce(max(s.position), 0) FROM person_phones s
                                                WHERE s.workspace_id = @workspace_id AND s.person_id = @to_id::uuid)
WHERE workspace_id = @workspace_id AND person_id = @from_id::uuid
RETURNING label, number;

-- name: MovePersonSignals :exec
-- The merged person's product signals become the survivor's (all the app role may change of a signal).
UPDATE signals SET person_id = @to_id::uuid
WHERE workspace_id = @workspace_id AND person_id = @from_id::uuid;

-- name: MergedMainOrganisation :many
-- The merged person's main organisation (not deleted) when the survivor has none (not deleted): it
-- becomes the survivor's main one. A link to a deleted organisation does not count (R-3.3.7, assumed).
SELECT po.organisation_id FROM person_organisations po
JOIN organisations o ON o.workspace_id = po.workspace_id AND o.id = po.organisation_id
WHERE po.workspace_id = @workspace_id AND po.person_id = @from_id::uuid AND po.is_primary AND o.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT FROM person_organisations s
    JOIN organisations so ON so.workspace_id = s.workspace_id AND so.id = s.organisation_id
    WHERE s.workspace_id = @workspace_id AND s.person_id = @to_id::uuid AND s.is_primary AND so.deleted_at IS NULL);

-- name: MovePersonLinks :many
-- The merged person's links to organisations the survivor is not linked to become the survivor's, none
-- of them their main one (MergedMainOrganisation decides that).
UPDATE person_organisations po
SET person_id = @to_id::uuid, is_primary = false
WHERE po.workspace_id = @workspace_id AND po.person_id = @from_id::uuid AND NOT EXISTS (
    SELECT FROM person_organisations s
    WHERE s.workspace_id = @workspace_id AND s.person_id = @to_id::uuid AND s.organisation_id = po.organisation_id)
RETURNING po.organisation_id;

-- name: DropPersonLinks :exec
-- The merged person's remaining links: to organisations the survivor is linked to already.
DELETE FROM person_organisations
WHERE workspace_id = @workspace_id AND person_id = @person_id;

-- name: MoveDealPeople :many
-- The merged person's places on deals the survivor is not on become the survivor's, with their role;
-- on a deal the survivor is on already, the survivor's role stays and the merged person's place goes.
WITH moved AS (
    UPDATE deal_people dp SET person_id = @to_id::uuid
    WHERE dp.workspace_id = @workspace_id AND dp.person_id = @from_id::uuid AND NOT EXISTS (
        SELECT FROM deal_people s WHERE s.workspace_id = @workspace_id AND s.deal_id = dp.deal_id AND s.person_id = @to_id::uuid)
    RETURNING dp.deal_id
), dropped AS (
    DELETE FROM deal_people dp
    WHERE dp.workspace_id = @workspace_id AND dp.person_id = @from_id::uuid
      AND dp.deal_id NOT IN (SELECT deal_id FROM moved)
    RETURNING dp.deal_id
)
SELECT deal_id FROM moved
UNION
SELECT deal_id FROM dropped
ORDER BY 1;

-- name: TouchDeals :exec
-- New versions of the deals: their people or organisation changed.
UPDATE deals SET version = version + 1
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: MoveOrganisationDeals :many
-- The merged organisation's deals become the survivor's (a new version each).
UPDATE deals SET organisation_id = @to_id::uuid, version = version + 1
WHERE workspace_id = @workspace_id AND organisation_id = @from_id::uuid
RETURNING id;

-- name: MoveActivities :many
-- The activities of the person (person) or the organisation (not person) from_id become to_id's.
UPDATE activities
SET person_id       = CASE WHEN @person::boolean THEN @to_id::uuid ELSE person_id END,
    organisation_id = CASE WHEN @person::boolean THEN organisation_id ELSE @to_id::uuid END,
    version         = version + 1
WHERE workspace_id = @workspace_id
  AND CASE WHEN @person::boolean THEN person_id = @from_id::uuid ELSE organisation_id = @from_id::uuid END
RETURNING id;

-- name: MoveNotes :many
-- The notes of the person (person) or the organisation (not person) from_id become to_id's.
UPDATE notes
SET person_id       = CASE WHEN @person::boolean THEN @to_id::uuid ELSE person_id END,
    organisation_id = CASE WHEN @person::boolean THEN organisation_id ELSE @to_id::uuid END,
    version         = version + 1
WHERE workspace_id = @workspace_id
  AND CASE WHEN @person::boolean THEN person_id = @from_id::uuid ELSE organisation_id = @from_id::uuid END
RETURNING id;

-- name: MoveOrganisationDomains :many
-- The merged organisation's domains become the survivor's, after its own, in their order.
UPDATE organisation_domains SET organisation_id = @to_id::uuid,
                                position = position + (SELECT coalesce(max(s.position), 0) FROM organisation_domains s
                                                       WHERE s.workspace_id = @workspace_id AND s.organisation_id = @to_id::uuid)
WHERE workspace_id = @workspace_id AND organisation_id = @from_id::uuid
RETURNING domain;

-- name: MoveOrganisationLinks :many
-- The links of people to the merged organisation become links to the survivor, but for people linked
-- to the survivor already.
UPDATE person_organisations po SET organisation_id = @to_id::uuid
WHERE po.workspace_id = @workspace_id AND po.organisation_id = @from_id::uuid AND NOT EXISTS (
    SELECT FROM person_organisations s
    WHERE s.workspace_id = @workspace_id AND s.person_id = po.person_id AND s.organisation_id = @to_id::uuid)
RETURNING po.person_id;

-- name: DropOrganisationLinks :many
-- The remaining links to the merged organisation (of people linked to the survivor too), answering
-- the people for whom it was their main organisation.
DELETE FROM person_organisations
WHERE workspace_id = @workspace_id AND organisation_id = @organisation_id
RETURNING person_id, is_primary;

-- name: MakePrimaryLinks :exec
-- The people's links to the organisation become their main ones (they had none after a merge).
UPDATE person_organisations SET is_primary = true
WHERE workspace_id = @workspace_id AND organisation_id = @organisation_id AND person_id = ANY (@person_ids::uuid[]);

-- name: TouchPeople :exec
-- New versions of the people: their organisations changed.
UPDATE people SET version = version + 1
WHERE workspace_id = @workspace_id AND id = ANY (@ids::uuid[]);

-- name: MarkPersonMerged :one
-- The merged person: deleted, merged into the survivor, with their custom values as given.
UPDATE people SET deleted_at = coalesce(deleted_at, now()), merged_into = @merged_into, custom = @custom, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: MarkOrganisationMerged :one
-- The merged organisation: deleted, merged into the survivor, with its custom values as given.
UPDATE organisations SET deleted_at = coalesce(deleted_at, now()), merged_into = @merged_into, custom = @custom, version = version + 1
WHERE workspace_id = @workspace_id AND id = @id
RETURNING *;

-- name: MovePersonProductUsers :exec
-- The merged person's product users become the survivor's, so the product's later events find the
-- survivor without following merged_into.
UPDATE product_users SET person_id = @to_id::uuid
WHERE workspace_id = @workspace_id AND person_id = @from_id::uuid;

-- name: RepeatedProductLeads :many
-- The merged person's leads in use of a product the survivor has a lead in use of too, each with the
-- survivor's: the merge folds the merged one into the survivor's (one lead per person and product).
SELECT m.id AS merged_lead_id, s.id AS survivor_lead_id FROM leads m
JOIN leads s ON s.workspace_id = m.workspace_id AND s.product_id = m.product_id
            AND s.person_id = @to_id::uuid AND s.deleted_at IS NULL
WHERE m.workspace_id = @workspace_id AND m.person_id = @from_id::uuid AND m.product_id IS NOT NULL AND m.deleted_at IS NULL
ORDER BY m.id
FOR NO KEY UPDATE OF m;

-- name: MoveLeadSignals :exec
-- The lead's signals name another lead (the survivor's lead of the product, on a merge).
UPDATE signals SET lead_id = @to_lead_id::uuid
WHERE workspace_id = @workspace_id AND lead_id = @from_lead_id::uuid;

-- name: MoveLeadActivities :many
-- The lead's activities name another lead of its line (the survivor's lead of the product, on a
-- person merge). A new version each.
UPDATE activities SET lead_id = @to_lead_id::uuid, version = version + 1
WHERE workspace_id = @workspace_id AND lead_id = @from_lead_id::uuid
RETURNING id;

-- name: MoveLeadNotes :many
-- The lead's notes name another lead of its line (the survivor's lead of the product, on a person
-- merge). A new version each.
UPDATE notes SET lead_id = @to_lead_id::uuid, version = version + 1
WHERE workspace_id = @workspace_id AND lead_id = @from_lead_id::uuid
RETURNING id;

-- name: MoveLeads :many
-- The leads of the person (person) or the organisation (not person) from_id become to_id's, deleted
-- ones too; those in retire are deleted as well (a merged person's product lead folded into the
-- survivor's). A new version each.
UPDATE leads
SET person_id       = CASE WHEN @person::boolean THEN @to_id::uuid ELSE person_id END,
    organisation_id = CASE WHEN @person::boolean THEN organisation_id ELSE @to_id::uuid END,
    deleted_at      = CASE WHEN id = ANY (@retire::uuid[]) THEN coalesce(deleted_at, now()) ELSE deleted_at END,
    updated_at      = now(),
    version         = version + 1
WHERE workspace_id = @workspace_id
  AND CASE WHEN @person::boolean THEN person_id = @from_id::uuid ELSE organisation_id = @from_id::uuid END
RETURNING id;

-- name: CombineListMembers :exec
-- The survivor's place on a list the merged record is on too becomes excluded, with the merged one's
-- reason, when the merged one's was excluded and the survivor's was not.
UPDATE prospect_list_members s
SET status = 'excluded', excluded_reason = m.excluded_reason, status_changed_at = now(), version = s.version + 1
FROM prospect_list_members m
WHERE s.workspace_id = @workspace_id AND m.workspace_id = @workspace_id AND m.list_id = s.list_id
  AND CASE WHEN @person::boolean THEN s.person_id = @to_id::uuid AND m.person_id = @from_id::uuid
           ELSE s.organisation_id = @to_id::uuid AND m.organisation_id = @from_id::uuid END
  AND m.status = 'excluded' AND s.status <> 'excluded';

-- name: DropRepeatedListMembers :many
-- The merged record's places on the lists the survivor is on too (a person or an organisation is on a
-- list at most once).
DELETE FROM prospect_list_members m
WHERE m.workspace_id = @workspace_id
  AND CASE WHEN @person::boolean THEN m.person_id = @from_id::uuid ELSE m.organisation_id = @from_id::uuid END
  AND EXISTS (
    SELECT FROM prospect_list_members s
    WHERE s.workspace_id = @workspace_id AND s.list_id = m.list_id
      AND CASE WHEN @person::boolean THEN s.person_id = @to_id::uuid ELSE s.organisation_id = @to_id::uuid END)
RETURNING m.id;

-- name: MoveListMembers :many
-- The merged record's other places on lists become the survivor's (a new version each).
UPDATE prospect_list_members
SET person_id       = CASE WHEN @person::boolean THEN @to_id::uuid ELSE person_id END,
    organisation_id = CASE WHEN @person::boolean THEN organisation_id ELSE @to_id::uuid END,
    version         = version + 1
WHERE workspace_id = @workspace_id
  AND CASE WHEN @person::boolean THEN person_id = @from_id::uuid ELSE organisation_id = @from_id::uuid END
RETURNING id;

-- name: MoveInsightScopes :exec
-- The insights about the merged record (a person, an organisation, or a lead folded into the
-- survivor's) are about the survivor instead: a new version each (R-3.3.8; assumed 2026-12-16, not
-- confirmed).
UPDATE insights SET scope_id = @to_id::uuid, version = version + 1
WHERE workspace_id = @workspace_id AND scope_type = @scope_type::text AND scope_id = @from_id::uuid;

-- name: MoveOutreachDrafts :exec
-- The outreach drafts to the merged person (person) or organisation (not person) are to the survivor
-- instead, whatever their status: a new version each (R-3.3.8).
UPDATE outreach_drafts
SET person_id       = CASE WHEN @person::boolean THEN @to_id::uuid ELSE person_id END,
    organisation_id = CASE WHEN @person::boolean THEN organisation_id ELSE @to_id::uuid END,
    version         = version + 1
WHERE workspace_id = @workspace_id
  AND CASE WHEN @person::boolean THEN person_id = @from_id::uuid ELSE organisation_id = @from_id::uuid END;
