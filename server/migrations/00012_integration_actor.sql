-- Integration principals (docs/SPEC.md §3.12; docs/proposals/inbound.md §3): capture tokens and ingest
-- keys run commands as the actor kind `integration`, so the event log, the idempotency keys and the
-- records that say who created them accept it. 00007 keeps the list of kinds in app_actor_kind_ok; the
-- two tables of 00002 carry their own copy, widened here to the same list.

-- +goose Up

CREATE OR REPLACE FUNCTION app_actor_kind_ok(kind text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN kind IN ('user', 'agent', 'system', 'integration');

ALTER TABLE events DROP CONSTRAINT events_actor_kind_check;
ALTER TABLE events ADD CONSTRAINT events_actor_kind_check CHECK (app_actor_kind_ok(actor_kind));

ALTER TABLE idempotency_keys DROP CONSTRAINT idempotency_keys_actor_kind_check;
ALTER TABLE idempotency_keys ADD CONSTRAINT idempotency_keys_actor_kind_check CHECK (app_actor_kind_ok(actor_kind));
