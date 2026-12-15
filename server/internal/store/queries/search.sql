-- Global search (docs/SPEC.md R-3.3.9): package server/internal/search. q is the lower-cased term,
-- contains the LIKE pattern of q (its % and _ escaped): anywhere, or at the start for a term shorter
-- than search.MinAnywhere, digits the digits of a term that is a
-- phone number ('' otherwise). A record matches when q is similar to a word of a field (pg_trgm's <%,
-- at the threshold the reader sets for its transaction) or is part of it; the best of its fields
-- ranks it (app_search_score). Deleted records are left out.

-- name: SetSearchThreshold :exec
-- The word similarity (0 to 1) from which <% matches, for the rest of the transaction.
SELECT set_config('pg_trgm.word_similarity_threshold', @threshold::text, true);

-- name: SearchPeople :many
-- People by name, email address or phone number.
WITH hits AS (
    SELECT p.id, app_search_score(lower(p.name), @q::text) AS score
    FROM people p
    WHERE p.workspace_id = @workspace_id AND p.deleted_at IS NULL
      AND (@q::text <% lower(p.name) OR lower(p.name) LIKE @contains::text)
    UNION ALL
    SELECT e.person_id, app_search_score(e.email, @q::text)
    FROM person_emails e
    WHERE e.workspace_id = @workspace_id AND (@q::text <% e.email OR e.email LIKE @contains::text)
    UNION ALL
    SELECT ph.person_id, app_search_score(app_phone_digits(ph.number), @digits::text)
    FROM person_phones ph
    WHERE ph.workspace_id = @workspace_id AND @digits::text <> ''
      AND app_phone_digits(ph.number) LIKE '%' || @digits::text || '%'
)
SELECT p.id, p.name,
       coalesce((SELECT e.email FROM person_emails e
                 WHERE e.workspace_id = p.workspace_id AND e.person_id = p.id
                 ORDER BY e.position LIMIT 1), '')::text AS email,
       max(h.score)::real AS score
FROM hits h
JOIN people p ON p.workspace_id = @workspace_id AND p.id = h.id
WHERE p.deleted_at IS NULL
GROUP BY p.workspace_id, p.id
ORDER BY score DESC, lower(p.name), p.id
LIMIT @row_limit;

-- name: SearchOrganisations :many
-- Organisations by name or domain.
WITH hits AS (
    SELECT o.id, app_search_score(lower(o.name), @q::text) AS score
    FROM organisations o
    WHERE o.workspace_id = @workspace_id AND o.deleted_at IS NULL
      AND (@q::text <% lower(o.name) OR lower(o.name) LIKE @contains::text)
    UNION ALL
    SELECT d.organisation_id, app_search_score(d.domain, @q::text)
    FROM organisation_domains d
    WHERE d.workspace_id = @workspace_id AND (@q::text <% d.domain OR d.domain LIKE @contains::text)
)
SELECT o.id, o.name,
       coalesce((SELECT d.domain FROM organisation_domains d
                 WHERE d.workspace_id = o.workspace_id AND d.organisation_id = o.id
                 ORDER BY d.position LIMIT 1), '')::text AS domain,
       max(h.score)::real AS score
FROM hits h
JOIN organisations o ON o.workspace_id = @workspace_id AND o.id = h.id
WHERE o.deleted_at IS NULL
GROUP BY o.workspace_id, o.id
ORDER BY score DESC, lower(o.name), o.id
LIMIT @row_limit;

-- name: SearchDeals :many
-- Deals of the lines the reader may see (all_lines, or lines) by title.
SELECT d.id, d.title, d.business_line_id, d.pipeline_id, d.status,
       app_search_score(lower(d.title), @q::text) AS score
FROM deals d
WHERE d.workspace_id = @workspace_id AND d.deleted_at IS NULL
  AND (@all_lines::boolean OR d.business_line_id = ANY (@lines::uuid[]))
  AND (@q::text <% lower(d.title) OR lower(d.title) LIKE @contains::text)
ORDER BY score DESC, lower(d.title), d.id
LIMIT @row_limit;

-- name: SearchLeads :many
-- Leads (not deleted) of the lines the reader may see (all_lines, or lines) by title.
SELECT l.id, l.title, l.business_line_id, l.status,
       app_search_score(lower(l.title), @q::text) AS score
FROM leads l
WHERE l.workspace_id = @workspace_id AND l.deleted_at IS NULL
  AND (@all_lines::boolean OR l.business_line_id = ANY (@lines::uuid[]))
  AND (@q::text <% lower(l.title) OR lower(l.title) LIKE @contains::text)
ORDER BY score DESC, lower(l.title), l.id
LIMIT @row_limit;
