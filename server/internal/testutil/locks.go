package testutil

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// lockWait is how long WaitBlocked waits at most: long enough for a slow CI runner.
const lockWait = 20 * time.Second

// WaitBlocked waits until n sessions of the pool's database wait for a lock the backend pid holds,
// for tests that hold a lock, start a command that must wait for it, then change what it waits for.
// It gives up after 20 seconds or when ctx ends. Each check is a query of its own: a transaction
// would see one snapshot of pg_stat_activity throughout.
func WaitBlocked(ctx context.Context, pool *pgxpool.Pool, pid, n int) error {
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	waiting := 0
	for {
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))", pid).Scan(&waiting); err != nil {
			return fmt.Errorf("watching the lock of backend %d: %w", pid, err)
		}
		if waiting >= n {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%d sessions waited for the lock of backend %d, want %d: %w", waiting, pid, n, ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}
