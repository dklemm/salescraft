package store_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The constraints of migration 33 that only the database enforces (docs/SPEC.md R-4.5.34; task
// auth/04): a person is blocked at most once per workspace, the reason is trimmed and 1 to 500
// characters when there is one, and the app role never moves a block to another person or workspace.
func TestBlockedMembersConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	user, by := newID(t), newID(t)
	for _, id := range []uuid.UUID{user, by} {
		if err := execGlobal(t, s, "INSERT INTO users (id, email, locale) VALUES ($1, $2, 'en-US')", id, "b-"+id.String()+"@example.com"); err != nil {
			t.Fatal(err)
		}
	}
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }
	const insert = "INSERT INTO blocked_members (workspace_id, user_id, blocked_by, blocked_at, reason) VALUES ($1, $2, $3, $4, $5)"
	now := time.Now()
	for what, reason := range map[string]string{
		"an empty reason":            "",
		"a reason with spaces":       " left ",
		"a reason of 501 characters": strings.Repeat("r", 501),
	} {
		wantCode(t, in(insert, ws, user, by, now, reason), "23514", "a block with "+what)
	}
	if err := in(insert, ws, user, by, now, strings.Repeat("r", 500)); err != nil {
		t.Fatalf("a block with a reason of 500 characters: %v", err)
	}
	wantCode(t, in(insert, ws, user, nil, now, nil), "23505", "a second block of the same person")
	if err := in("UPDATE blocked_members SET blocked_by = NULL, reason = NULL, blocked_at = now() WHERE workspace_id = $1", ws); err != nil {
		t.Fatalf("blocking again by crmd itself, without a reason: %v", err)
	}
	for _, sql := range []string{
		"UPDATE blocked_members SET user_id = user_id WHERE workspace_id = $1",
		"UPDATE blocked_members SET workspace_id = workspace_id WHERE workspace_id = $1",
	} {
		wantCode(t, in(sql, ws), "42501", sql)
	}
}
