package store_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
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

// InsertEvent dates the event at the occurred_at it is given (a dated run's time, crm-core/14), and at
// the transaction's start, as the other timestamps it writes, without one.
func TestInsertEventOccurredAt(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	at := time.Date(2026, 8, 17, 9, 30, 15, 123456000, time.UTC)
	err := s.WithTenant(t.Context(), ws, func(q *db.Queries, tx pgx.Tx) error {
		for _, given := range []*time.Time{&at, nil} {
			id := uuid.Must(uuid.NewV7())
			if err := q.InsertEvent(t.Context(), db.InsertEventParams{
				WorkspaceID: ws, ID: id, ActorKind: "system", ActorID: uuid.Nil, Command: "test.fixture",
				Arguments: []byte("{}"), Entities: []byte("[]"), Result: []byte("{}"), OccurredAt: given,
			}); err != nil {
				return err
			}
			var occurred, start time.Time
			if err := tx.QueryRow(t.Context(), "SELECT occurred_at, now() FROM events WHERE id = $1", id).Scan(&occurred, &start); err != nil {
				return err
			}
			want := start
			if given != nil {
				want = *given
			}
			if !occurred.Equal(want) {
				t.Errorf("given %v: occurred at %v, want %v", given, occurred, want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
