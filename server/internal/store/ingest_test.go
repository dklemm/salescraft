package store_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/store"
)

// The constraints of migration 13 that only the database enforces (docs/SPEC.md §3.10): a salt of 32
// bytes, a hint of 4 base64url characters, a key's product of its own workspace, and an app role that
// may set only when a key was revoked and last used: never its salt, name or product, and never
// delete one, so the events a key signed keep naming it.
func TestIngestKeyConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, product, key := newID(t), newID(t), newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Line', 'teal', 'EUR')", ws, line)
	mustExec("INSERT INTO products (workspace_id, id, business_line_id, name) VALUES ($1, $2, $3, 'App')", ws, product, line)

	const insert = "INSERT INTO ingest_keys (workspace_id, id, product_id, name, salt, secret_hint, created_by_kind) VALUES ($1, $2, $3, $4, $5, $6, $7)"
	salt := bytes.Repeat([]byte{1}, 32)
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), product, "K", salt[:31], "abcd", "user"), "23514", "a salt of 31 bytes")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), product, "K", salt, "abc", "user"), "23514", "a hint of 3 characters")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), product, "K", salt, "ab+d", "user"), "23514", "a hint outside base64url")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), product, " K", salt, "abcd", "user"), "23514", "a name with surrounding spaces")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), product, "K", salt, "abcd", "robot"), "23514", "an unknown actor kind")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), newID(t), "K", salt, "abcd", "user"), "23503", "a product that is not there")
	mustExec(insert, ws, key, product, "K", salt, "ab_-", "integration")

	mustExec("UPDATE ingest_keys SET revoked_at = now(), last_used_at = now() WHERE id = $1", key)
	for _, sql := range []string{
		"UPDATE ingest_keys SET salt = $2 WHERE id = $1",
		"UPDATE ingest_keys SET name = 'Other' WHERE id = $1 AND $2::bytea IS NOT NULL",
		"UPDATE ingest_keys SET product_id = id WHERE id = $1 AND $2::bytea IS NOT NULL",
	} {
		wantCode(t, execIn(t, s, ws, sql, key, bytes.Repeat([]byte{2}, 32)), insufficientPrivilege, sql)
	}
	wantCode(t, execIn(t, s, ws, "DELETE FROM ingest_keys WHERE id = $1", key), insufficientPrivilege, "deleting a key")
}

// The constraints of migration 18 that only the database enforces (docs/SPEC.md R-3.10.7): one product
// user per product and external id, and one signal per product and event id; a signal's type, ids and
// properties as ingest.record checks them; a product user's person is all the app role may change;
// signals are append-only but for their person and lead.
func TestProductUserAndSignalConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, product, person, key, lead, pu := newID(t), newID(t), newID(t), newID(t), newID(t), newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Line', 'teal', 'EUR')", ws, line)
	mustExec("INSERT INTO products (workspace_id, id, business_line_id, name) VALUES ($1, $2, $3, 'App')", ws, product, line)
	mustExec("INSERT INTO people (workspace_id, id, name, created_by_kind) VALUES ($1, $2, 'Ada', 'system')", ws, person)
	mustExec("INSERT INTO ingest_keys (workspace_id, id, product_id, name, salt, secret_hint, created_by_kind) VALUES ($1, $2, $3, 'K', $4, 'abcd', 'system')",
		ws, key, product, bytes.Repeat([]byte{1}, 32))
	mustExec("INSERT INTO leads (workspace_id, id, business_line_id, title, source, person_id, product_id, created_by_kind) VALUES ($1, $2, $3, 'Lead', 'ingest', $4, $5, 'system')",
		ws, lead, line, person, product)

	const insertUser = "INSERT INTO product_users (workspace_id, id, product_id, external_user_id, person_id) VALUES ($1, $2, $3, $4, $5)"
	mustExec(insertUser, ws, pu, product, "u_1", person)
	wantCode(t, execIn(t, s, ws, insertUser, ws, newID(t), product, "u_1", person), "23505", "a second product user with the id")
	wantCode(t, execIn(t, s, ws, insertUser, ws, newID(t), product, "", person), "23514", "an empty external id")
	wantCode(t, execIn(t, s, ws, insertUser, ws, newID(t), product, strings.Repeat("u", 201), person), "23514", "an external id of 201 characters")
	wantCode(t, execIn(t, s, ws, insertUser, ws, uuid.New(), product, "u_2", person), "23514", "a version 4 id")
	wantCode(t, execIn(t, s, ws, insertUser, ws, newID(t), newID(t), "u_2", person), "23503", "a product that is not there")
	mustExec("UPDATE product_users SET person_id = person_id WHERE id = $1", pu)
	wantCode(t, execIn(t, s, ws, "UPDATE product_users SET external_user_id = 'x' WHERE id = $1", pu), insufficientPrivilege, "changing the external id")
	wantCode(t, execIn(t, s, ws, "DELETE FROM product_users WHERE id = $1", pu), insufficientPrivilege, "deleting a product user")

	const insertSignal = `INSERT INTO signals (workspace_id, id, product_id, person_id, lead_id, type, external_event_id, properties, occurred_at, ingest_key_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now(), $9)`
	sig := newID(t)
	mustExec(insertSignal, ws, sig, product, person, lead, "signup", "e1", `{"seats": 3}`, key)
	wantCode(t, execIn(t, s, ws, insertSignal, ws, newID(t), product, person, lead, "usage", "e1", "{}", key), "23505", "a second signal with the event id")
	for what, args := range map[string][]any{
		"a type with capitals":         {"Signup", "e2", "{}"},
		"a type of 65 characters":      {"a" + strings.Repeat("b", 64), "e2", "{}"},
		"an empty event id":            {"usage", "", "{}"},
		"properties that are an array": {"usage", "e2", "[]"},
		"properties over 32 KiB":       {"usage", "e2", `{"x": "` + strings.Repeat("x", 32768) + `"}`},
	} {
		wantCode(t, execIn(t, s, ws, insertSignal, ws, newID(t), product, person, lead, args[0], args[1], args[2], key), "23514", what)
	}
	wantCode(t, execIn(t, s, ws, insertSignal, ws, newID(t), product, person, lead, "usage", "e3", "{}", newID(t)), "23503", "a key that is not there")
	// What ingest.record maps to invalid_input should its own checks miss it (review finding
	// server-store#1): the size bound, and the values jsonb refuses.
	err := execIn(t, s, ws, insertSignal, ws, newID(t), product, person, lead, "usage", "e4", `{"a": [`+strings.TrimSuffix(strings.Repeat("1e1000,", 40), ",")+`]}`, key)
	if !store.CheckViolation(err, "signals_properties_check") || store.CheckViolation(err, "signals_type_check") {
		t.Errorf("exponents written out over 32 KiB: %v, want a violation of signals_properties_check", err)
	}
	for what, props := range map[string]string{"a \\u0000": `{"a": "\u0000"}`, "a lone surrogate": `{"a": "\ud800"}`, "a number out of range": `{"a": 1e200000}`} {
		if err := execIn(t, s, ws, insertSignal, ws, newID(t), product, person, lead, "usage", "e5", props, key); !store.InvalidValue(err) {
			t.Errorf("%s: %v, want a value Postgres refuses", what, err)
		}
	}
	// Its person and lead are all the app role may change: a merge moves them (assumed 2026-12-15, not
	// confirmed; docs/assumptions/inbound.md#a95; migration 22: a person merge folds a product lead into
	// the survivor's).
	mustExec("UPDATE signals SET person_id = person_id WHERE id = $1", sig)
	mustExec("UPDATE signals SET lead_id = lead_id WHERE id = $1", sig)
	for _, sql := range []string{
		"UPDATE signals SET type = 'usage' WHERE id = $1",
		"UPDATE signals SET product_id = product_id WHERE id = $1",
		"UPDATE signals SET properties = '{}' WHERE id = $1",
		"DELETE FROM signals WHERE id = $1",
	} {
		wantCode(t, execIn(t, s, ws, sql, sig), insufficientPrivilege, sql)
	}
}
