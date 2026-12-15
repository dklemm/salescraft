-- Merging people and organisations (docs/SPEC.md R-3.3.8): a merge rewrites the person_ref and org_ref
-- custom values (R-3.8.6) that name the record merged away, so they name the survivor.

-- +goose Up

-- custom with every value of one of the keys that is the reference from_id replaced by to_id; the
-- other values as they are. References are kept as the id's text (the custom field validator writes
-- them so).
CREATE FUNCTION app_rewrite_ref(custom jsonb, keys text[], from_id uuid, to_id uuid) RETURNS jsonb
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN coalesce((
        SELECT jsonb_object_agg(e.key, CASE
                                           WHEN e.key = ANY (keys) AND e.value = to_jsonb(from_id::text) THEN to_jsonb(to_id::text)
                                           ELSE e.value
                                       END)
        FROM jsonb_each(custom) AS e), '{}'::jsonb);

-- A merge gives the merged record's addresses, phones and domains to the survivor (after its own):
-- the only change these rows ever get, so the app role may update only their owner and position.
GRANT UPDATE (person_id, position) ON person_emails TO crm_app;
GRANT UPDATE (person_id, position) ON person_phones TO crm_app;
GRANT UPDATE (organisation_id, position) ON organisation_domains TO crm_app;

-- A merge reads every relationship of a person or an organisation, deleted ones too; the indexes of
-- migration 7 on these columns hold only relationships in use.
CREATE INDEX relationships_person ON relationships (workspace_id, person_id) WHERE person_id IS NOT NULL;
CREATE INDEX relationships_organisation ON relationships (workspace_id, organisation_id) WHERE organisation_id IS NOT NULL;
