package store_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The constraints of migration 17 that only the database enforces (docs/SPEC.md R-3.9.1, R-3.9.5): a token's
// SHA-256 of 32 bytes, unique across workspaces, a hint of 4 base64url characters, a line of its own
// workspace, and an app role that may change only a token's name, when it was revoked and when last
// used: never its hash, line or deal allowance, and never delete one, so the events it wrote keep
// naming it.
func TestCaptureTokenConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws, other := newWorkspace(t, s), newWorkspace(t, s)
	line, otherLine, token := newID(t), newID(t), newID(t)
	mustExec := func(ws uuid.UUID, sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	const lines = "INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Line', 'teal', 'EUR')"
	mustExec(ws, lines, ws, line)
	mustExec(other, lines, other, otherLine)

	const insert = "INSERT INTO capture_tokens (workspace_id, id, business_line_id, name, token_hash, token_hint, created_by_kind) VALUES ($1, $2, $3, $4, $5, $6, $7)"
	hash := bytes.Repeat([]byte{1}, 32)
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, "T", hash[:31], "abcd", "user"), "23514", "a hash of 31 bytes")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, "T", hash, "ab+d", "user"), "23514", "a hint outside base64url")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, " T", hash, "abcd", "user"), "23514", "a name with surrounding spaces")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, "", hash, "abcd", "user"), "23514", "an empty name")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, strings.Repeat("a", 101), hash, "abcd", "user"), "23514", "a name of 101 characters")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), line, "T", hash, "abcd", "robot"), "23514", "an unknown actor kind")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), otherLine, "T", hash, "abcd", "user"), "23503", "another workspace's line")
	mustExec(ws, insert, ws, token, line, "T", hash, "ab_-", "integration")
	wantCode(t, execIn(t, s, other, insert, other, newID(t), otherLine, "T", hash, "abcd", "user"), "23505", "another workspace's token with the same hash")

	mustExec(ws, "UPDATE capture_tokens SET name = 'Renamed', revoked_at = now(), last_used_at = now() WHERE id = $1", token)
	// The app role may rename a token directly, so the name's CHECK is the guard on that path too.
	wantCode(t, execIn(t, s, ws, "UPDATE capture_tokens SET name = '' WHERE id = $1", token), "23514", "renaming a token to an empty name")
	for _, sql := range []string{
		"UPDATE capture_tokens SET token_hash = $2 WHERE id = $1",
		"UPDATE capture_tokens SET allow_deals = true WHERE id = $1 AND $2::bytea IS NOT NULL",
		"UPDATE capture_tokens SET expires_at = now() WHERE id = $1 AND $2::bytea IS NOT NULL",
		"UPDATE capture_tokens SET business_line_id = id WHERE id = $1 AND $2::bytea IS NOT NULL",
	} {
		wantCode(t, execIn(t, s, ws, sql, token, bytes.Repeat([]byte{2}, 32)), insufficientPrivilege, sql)
	}
	wantCode(t, execIn(t, s, ws, "DELETE FROM capture_tokens WHERE id = $1", token), insufficientPrivilege, "deleting a token")
}
