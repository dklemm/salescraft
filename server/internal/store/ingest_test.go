package store_test

import (
	"bytes"
	"testing"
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
