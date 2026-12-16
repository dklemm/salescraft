-- The size and summary of a proposal's input, kept beside it (docs/SPEC.md R-3.13.7; task agents/14):
-- proposals.list answers them in place of the input, which takes up to a command's body limit, so the
-- list queries (ListLiveProposals, ListSettledProposals) never read an input at all. Both are stored
-- generated columns: every insert computes them, whoever inserts, and adding them computes them for the
-- rows already stored. The functions are proposal.Summarize and the compact size the Go side answered
-- before (server/internal/proposal/summary.go), byte for byte; a property test in
-- server/internal/proposal pins them together.

-- +goose Up

-- A string as Go's encoding/json writes it: Postgres's escaping (", \, \b, \f, \n, \r, \t short, other
-- control characters \u00xx) and Go's own on top (<, >, & and U+2028, U+2029 as \u escapes).
CREATE FUNCTION app_go_json_string(s text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN replace(replace(replace(replace(replace(to_jsonb(s)::text,
        '<', '\u003c'), '>', '\u003e'), '&', '\u0026'), U&'\2028', '\u2028'), U&'\2029', '\u2029');

-- The size in bytes of the JSON value as Postgres writes it without its spaces (": " and ", "):
-- json.Compact of the text a jsonb reads as.
-- +goose StatementBegin
CREATE FUNCTION app_json_compact_size(j jsonb) RETURNS integer
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE
    SET search_path FROM CURRENT
AS $$
BEGIN
    CASE jsonb_typeof(j)
        WHEN 'object' THEN
            RETURN 2 + coalesce((SELECT sum(octet_length(to_jsonb(e.key)::text) + 1 + app_json_compact_size(e.value)) + count(*) - 1
                                 FROM jsonb_each(j) AS e), 0);
        WHEN 'array' THEN
            RETURN 2 + coalesce((SELECT sum(app_json_compact_size(e.value)) + count(*) - 1
                                 FROM jsonb_array_elements(j) AS e (value)), 0);
        ELSE
            RETURN octet_length(j::text);
    END CASE;
END
$$;
-- +goose StatementEnd

-- The summary of a command's input, as proposal.Summarize writes it (encoding/json): every string cut to
-- 200 characters (199 and "…"), every array to its first 20 items, object keys in byte order, compact.
-- +goose StatementBegin
CREATE FUNCTION app_proposal_input_summary(j jsonb) RETURNS text
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE
    SET search_path FROM CURRENT
AS $$
DECLARE
    s text;
BEGIN
    CASE jsonb_typeof(j)
        WHEN 'object' THEN
            RETURN '{' || coalesce((SELECT string_agg(app_go_json_string(e.key) || ':' || app_proposal_input_summary(e.value), ',' ORDER BY e.key COLLATE "C")
                                    FROM jsonb_each(j) AS e), '') || '}';
        WHEN 'array' THEN
            RETURN '[' || coalesce((SELECT string_agg(app_proposal_input_summary(j -> i), ',' ORDER BY i)
                                    FROM generate_series(0, least(jsonb_array_length(j), 20) - 1) AS i), '') || ']';
        WHEN 'string' THEN
            s := j #>> '{}';
            IF char_length(s) > 200 THEN
                s := left(s, 199) || U&'\2026';
            END IF;
            RETURN app_go_json_string(s);
        ELSE
            RETURN j::text;
    END CASE;
END
$$;
-- +goose StatementEnd

ALTER TABLE proposals
    ADD COLUMN input_bytes integer GENERATED ALWAYS AS (app_json_compact_size(input)) STORED NOT NULL,
    ADD COLUMN input_summary json GENERATED ALWAYS AS (app_proposal_input_summary(input)::json) STORED NOT NULL;
