package capture

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The rate one capture token may send requests at (R-3.9.2): 60 a minute, up to 20 at once.
const (
	RequestsPerMinute = 60
	RequestBurst      = 20
)

// touchInterval is how often a token's last use is written at most.
const touchInterval = 5 * time.Minute

// Authenticator finds the capture token a bearer request presents.
type Authenticator struct {
	store *store.Store
	now   func() time.Time
}

// NewAuthenticator reads the tokens through st; now is the clock expiry is checked against (nil:
// time.Now).
func NewAuthenticator(st *store.Store, now func() time.Time) *Authenticator {
	if now == nil {
		now = time.Now
	}
	return &Authenticator{store: st, now: now}
}

// Verify answers the integration actor of the capture token in the workspace: its id the token's, its
// one line the token's, its scope capture.submit alone. A token of another form, unknown here, revoked
// or expired is command.ErrUnauthenticated, the same answer for each (R-3.9.2). It records the token's
// use, at most once per 5 minutes.
func (a *Authenticator) Verify(ctx context.Context, ws uuid.UUID, token string) (command.Actor, error) {
	hash, ok := ParseToken(token)
	if !ok || ws == uuid.Nil {
		return command.Actor{}, command.ErrUnauthenticated
	}
	now := a.now()
	var (
		row   db.GetCaptureTokenByHashRow
		found bool
	)
	err := a.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		row, err = q.GetCaptureTokenByHash(ctx, db.GetCaptureTokenByHashParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the token: %w", err)
		}
		found = row.RevokedAt == nil && (row.ExpiresAt == nil || now.Before(*row.ExpiresAt))
		if !found || (row.LastUsedAt != nil && now.Sub(*row.LastUsedAt) < touchInterval) {
			return nil
		}
		if err := q.TouchCaptureToken(ctx, db.TouchCaptureTokenParams{WorkspaceID: ws, ID: row.ID, Now: now, StaleBefore: now.Add(-touchInterval)}); err != nil {
			return fmt.Errorf("record the token's use: %w", err)
		}
		return nil
	})
	if err != nil {
		return command.Actor{}, fmt.Errorf("capture: authenticate: %w", err)
	}
	if !found {
		return command.Actor{}, command.ErrUnauthenticated
	}
	return command.Actor{
		Kind: command.ActorIntegration, ID: row.ID, Workspace: ws,
		Lines: command.OnlyLines(row.BusinessLineID), Scope: []string{SubmitCommand},
	}, nil
}
