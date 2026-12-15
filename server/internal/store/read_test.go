package store_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// readOnlyTransaction is SQLSTATE 25006: a write in a read-only transaction.
const readOnlyTransaction = "25006"

// ReadTenant (docs/SPEC.md R-3.16.6) reads the workspace's rows, and only its rows, in one read-only REPEATABLE READ
// transaction: a write in it is refused, and a row committed meanwhile by another transaction stays
// out of its snapshot.
func TestReadTenant(t *testing.T) {
	s, _ := newStore(t)
	id, other := newWorkspace(t, s), newWorkspace(t, s)

	var level, readOnly string
	var seen []uuid.UUID
	err := s.ReadTenant(t.Context(), id, func(q *db.Queries, tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), "SELECT current_setting('transaction_isolation'), current_setting('transaction_read_only')").Scan(&level, &readOnly); err != nil {
			return err
		}
		rows, err := tx.Query(t.Context(), "SELECT id FROM workspaces")
		if err != nil {
			return err
		}
		seen, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		// A change committed meanwhile by another transaction is not in this one's snapshot.
		if uerr := execIn(t, s, id, "UPDATE workspaces SET name = 'Renamed'"); uerr != nil {
			t.Fatalf("rename: %v", uerr)
		}
		w, gerr := q.GetWorkspace(t.Context(), id)
		if gerr != nil || w.Name == "Renamed" {
			t.Errorf("after a commit elsewhere: %+v %v", w, gerr)
		}
		_, err = q.GetWorkspace(t.Context(), other)
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("another workspace's row: %v, want none", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if level != "repeatable read" || readOnly != "on" || len(seen) != 1 || seen[0] != id {
		t.Errorf("isolation %q, read only %q, workspaces %v", level, readOnly, seen)
	}

	err = s.ReadTenant(t.Context(), id, func(_ *db.Queries, tx pgx.Tx) error {
		_, werr := tx.Exec(t.Context(), "UPDATE workspaces SET name = 'Changed'")
		return werr
	})
	wantCode(t, err, readOnlyTransaction, "a write in ReadTenant")
	if w, gerr := getWorkspace(t, s, id); gerr != nil || w.Name != "Renamed" {
		t.Errorf("the workspace after a refused write: %+v %v", w, gerr)
	}
}

func TestReadTenantNeedsAWorkspace(t *testing.T) {
	s, _ := newStore(t)
	called := false
	err := s.ReadTenant(t.Context(), uuid.Nil, func(*db.Queries, pgx.Tx) error { called = true; return nil })
	if !errors.Is(err, store.ErrNoWorkspace) || called {
		t.Errorf("ReadTenant(uuid.Nil) = %v, fn called %v; want ErrNoWorkspace without calling fn", err, called)
	}
}

// StatementTimeout recognises a statement cancelled by statement_timeout, and nothing else.
func TestStatementTimeout(t *testing.T) {
	s, _ := newStore(t)
	id := newWorkspace(t, s)
	err := s.ReadTenant(t.Context(), id, func(_ *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL statement_timeout = '10ms'"); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "SELECT pg_sleep(1)")
		return err
	})
	if !store.StatementTimeout(err) {
		t.Errorf("a statement past its timeout: %v", err)
	}
	if store.StatementTimeout(errors.New("other")) || store.StatementTimeout(nil) {
		t.Error("another error counts as a timeout")
	}
}
