package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// keyParams identifies a request under an idempotency key: the actor's key, and the hash of the
// command and its input.
type keyParams struct {
	actor *Actor
	key   string
	hash  []byte
	now   time.Time
}

// lookupKey returns the stored result for the key, if an unexpired one exists. The same key with
// another command or input is ErrIdempotencyKeyReused.
func lookupKey(ctx context.Context, q *db.Queries, cmd Command, k *keyParams) (Result, bool, error) {
	row, err := q.GetIdempotencyKey(ctx, db.GetIdempotencyKeyParams{
		WorkspaceID: k.actor.Workspace, ActorKind: string(k.actor.Kind), ActorID: k.actor.ID, Key: k.key, Now: k.now,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Result{}, false, nil
	case err != nil:
		return Result{}, false, fmt.Errorf("look up the idempotency key: %w", err)
	case row.Command != cmd.Info().Name || !bytes.Equal(row.RequestHash, k.hash):
		return Result{}, false, ErrIdempotencyKeyReused
	}
	typ := cmd.OutputType()
	if row.Proposed {
		typ = reflect.TypeFor[Proposal]()
	}
	out := reflect.New(typ)
	if err := json.Unmarshal(row.Result, out.Interface()); err != nil {
		return Result{}, false, fmt.Errorf("decode the stored result: %w", err)
	}
	var refs []EntityRef
	if err := json.Unmarshal(row.Entities, &refs); err != nil {
		return Result{}, false, fmt.Errorf("decode the stored entities: %w", err)
	}
	return Result{Output: out.Elem().Interface(), Entities: refs, EventID: row.EventID, Replayed: true, Proposed: row.Proposed}, true, nil
}

// storeKey keeps the run's result (proposed: a Proposal, R-3.12.4) under the key for IdempotencyTTL, first deleting the workspace's
// expired keys. It returns errKeyRaced when a concurrent run with the same key committed first: that
// insert waits for the other transaction, so the loser always sees the winner's row.
func storeKey(ctx context.Context, q *db.Queries, k *keyParams, name string, eventID uuid.UUID, rec record, proposed bool) error {
	err := q.DeleteExpiredIdempotencyKeys(ctx, db.DeleteExpiredIdempotencyKeysParams{WorkspaceID: k.actor.Workspace, Now: k.now})
	if err != nil {
		return fmt.Errorf("delete expired idempotency keys: %w", err)
	}
	n, err := q.InsertIdempotencyKey(ctx, db.InsertIdempotencyKeyParams{
		WorkspaceID: k.actor.Workspace, ActorKind: string(k.actor.Kind), ActorID: k.actor.ID, Key: k.key,
		Command: name, RequestHash: k.hash, EventID: eventID, Result: rec.output, Entities: rec.entities,
		CreatedAt: k.now, ExpiresAt: k.now.Add(IdempotencyTTL), Proposed: proposed,
	})
	switch {
	case err != nil:
		return fmt.Errorf("store the idempotency key: %w", err)
	case n == 0:
		return errKeyRaced
	}
	return nil
}
