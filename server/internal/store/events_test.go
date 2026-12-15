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

// The event log and the idempotency keys accept exactly the kinds of actor (migration 12 added
// `integration`, the capture tokens and ingest keys of docs/SPEC.md §3.12), and the records that say
// who created them use the same list (app_actor_kind_ok).
func TestActorKindChecks(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	insert := func(kind string) (eventErr, keyErr error) {
		eventErr = s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
			id := uuid.Must(uuid.NewV7())
			return q.InsertEvent(t.Context(), db.InsertEventParams{
				WorkspaceID: ws, ID: id, ActorKind: kind, ActorID: uuid.Must(uuid.NewV7()), Command: "test.fixture",
				Arguments: []byte("{}"), Entities: []byte("[]"), Result: []byte("{}"),
			})
		})
		keyErr = s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
			event, err := insertEvent(t.Context(), q, ws)
			if err != nil {
				return err
			}
			now := time.Now()
			_, err = q.InsertIdempotencyKey(t.Context(), db.InsertIdempotencyKeyParams{
				WorkspaceID: ws, ActorKind: kind, ActorID: uuid.Must(uuid.NewV7()), Key: "k", Command: "test.fixture",
				RequestHash: make([]byte, 32), EventID: event, Result: []byte("{}"), Entities: []byte("[]"),
				CreatedAt: now, ExpiresAt: now.Add(time.Hour),
			})
			return err
		})
		return eventErr, keyErr
	}
	for _, kind := range []string{"user", "agent", "system", "integration"} {
		eventErr, keyErr := insert(kind)
		if eventErr != nil || keyErr != nil {
			t.Errorf("actor kind %s: event %v, idempotency key %v", kind, eventErr, keyErr)
		}
	}
	for _, kind := range []string{"", "robot", "Integration"} {
		eventErr, keyErr := insert(kind)
		wantConstraint(t, eventErr, "events_actor_kind_check", "event by "+kind)
		wantConstraint(t, keyErr, "idempotency_keys_actor_kind_check", "idempotency key by "+kind)
	}
	var created bool
	err := s.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT app_actor_kind_ok('integration') AND NOT app_actor_kind_ok('robot')").Scan(&created)
	})
	if err != nil || !created {
		t.Errorf("app_actor_kind_ok: integration accepted and robot refused = %v, %v", created, err)
	}
}
