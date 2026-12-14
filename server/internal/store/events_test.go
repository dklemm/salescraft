package store_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The event log is append-only for the app role: it may insert and read events, never change or
// delete them (docs/SPEC.md §3.12). Idempotency keys may be deleted (expiry), never changed.
func TestEventsAreAppendOnly(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		_, err := insertEvent(t.Context(), q, ws)
		return err
	})
	if err != nil {
		t.Fatalf("insert an event: %v", err)
	}
	for _, sql := range []string{
		"UPDATE events SET command = 'changed'",
		"DELETE FROM events",
		"TRUNCATE events",
		"UPDATE idempotency_keys SET key = 'changed'",
		"TRUNCATE idempotency_keys",
	} {
		wantCode(t, execIn(t, s, ws, sql), insufficientPrivilege, sql)
	}
	if err := execIn(t, s, ws, "DELETE FROM idempotency_keys WHERE expires_at < now()"); err != nil {
		t.Errorf("delete expired idempotency keys: %v", err)
	}
}
