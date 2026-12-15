-- Global search (docs/SPEC.md R-3.3.9): people by name, email address and phone number, organisations
-- by name and domain, deals by title, typo-tolerant with trigram similarity (pg_trgm). pg_trgm is a
-- trusted extension: the database's owner creates it without being a superuser (PostgreSQL 13 and
-- later). The indexes are GIN trigram indexes, which serve the word-similarity operator (<%) and
-- substring matches (LIKE '%...%') the search queries use.

-- +goose Up

CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- The digits of a phone number as entered ("+41 44 668 18 00" is 41446681800): what a search by
-- number compares, whatever the spaces, dashes and brackets.
CREATE FUNCTION app_phone_digits(number text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN regexp_replace(number, '[^0-9]', '', 'g');

-- How well the search term q (lower-cased) matches a field (lower-cased): its word similarity and
-- its similarity to the whole field (each 0 to 1, the second preferring the closer of two near
-- matches), plus 3 for the whole field, 2 for its start, 1 for the start of one of its words (any of
-- them, not only where q first occurs; q's regular expression characters escaped) and 0.5 for anywhere
-- else in it, so exact and prefix matches rank above near ones.
CREATE FUNCTION app_search_score(field text, q text) RETURNS real
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN (word_similarity(q, field) + similarity(q, field)
        + CASE
              WHEN field = q THEN 3
              WHEN starts_with(field, q) THEN 2
              WHEN field ~ ('(^|[^[:alnum:]])' || regexp_replace(q, '([.^$*+?()\[\]{}|\\])', '\\\1', 'g')) THEN 1
              WHEN strpos(field, q) > 0 THEN 0.5
              ELSE 0
          END)::real;

CREATE INDEX people_name_trgm ON people USING gin (lower(name) gin_trgm_ops);
CREATE INDEX person_emails_email_trgm ON person_emails USING gin (email gin_trgm_ops);
CREATE INDEX person_phones_digits_trgm ON person_phones USING gin (app_phone_digits(number) gin_trgm_ops);
CREATE INDEX organisations_name_trgm ON organisations USING gin (lower(name) gin_trgm_ops);
CREATE INDEX organisation_domains_domain_trgm ON organisation_domains USING gin (domain gin_trgm_ops);
CREATE INDEX deals_title_trgm ON deals USING gin (lower(title) gin_trgm_ops);
