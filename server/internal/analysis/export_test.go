package analysis

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/store"
)

// Unexported helpers, exposed to the package's external tests.
var EncodedLen = encodedLen

// QueryErrorOf is what a reader answers for err, an error of the tool's own statements, or of the
// caller's when caller is set.
func QueryErrorOf(ctx context.Context, err error, caller bool) error {
	if caller {
		err = &callerError{err: err}
	}
	r := &Reader{query: queryLimits{timeout: QueryTimeout}}
	return r.queryError(ctx, err)
}

// Slots are querySlots, for the tests of their accounting.
type Slots struct{ s *querySlots }

// NewSlots are query slots: all in all, perWorkspace per workspace, waiting up to wait.
func NewSlots(all, perWorkspace int, wait time.Duration) Slots {
	return Slots{newQuerySlots(all, perWorkspace, wait)}
}

// Acquire takes a slot for the workspace.
func (s Slots) Acquire(ctx context.Context, ws uuid.UUID) (func(), error) {
	return s.s.acquire(ctx, ws)
}

// InUse is how many slots of all are taken, and how many workspaces hold one.
func (s Slots) InUse() (all, workspaces int) {
	s.s.mu.Lock()
	defer s.s.mu.Unlock()
	return len(s.s.all), len(s.s.used)
}

// SlotsFor are the slots a reader on a pool of maxConns connections has: in all and per workspace.
func SlotsFor(maxConns int) (all, perWorkspace int) {
	s := slotsFor(maxConns)
	return cap(s.all), s.perWorkspace
}

// ErrQueryRoleUnsafeForTest is store.ErrQueryRoleUnsafe as ReadAnalytics answers it.
var ErrQueryRoleUnsafeForTest = fmt.Errorf("%w: role crm_query may execute set_config(text,text,boolean)", store.ErrQueryRoleUnsafe)
