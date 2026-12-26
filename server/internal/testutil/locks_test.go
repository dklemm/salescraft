package testutil_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/testutil"
)

// WaitBlocked returns once the sessions wait for the holder's lock, and fails when fewer do in time.
func TestWaitBlocked(t *testing.T) {
	d := testutil.NewDB(t)
	ctx := t.Context()
	holder, err := d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }() // the test only holds the lock
	var pid int
	if err := holder.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock(42)"); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err := testutil.WaitBlocked(short, d.App, pid, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("with no session waiting: %v, want the deadline", err)
	}
	waited := make(chan error, 1)
	go func() {
		_, err := d.App.Exec(ctx, "SELECT pg_advisory_lock(42), pg_advisory_unlock(42)")
		waited <- err
	}()
	if err := testutil.WaitBlocked(ctx, d.App, pid, 1); err != nil {
		t.Fatalf("with a session waiting: %v", err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-waited; err != nil {
		t.Errorf("the waiting session: %v", err)
	}
}
