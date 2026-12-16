package oauth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Reader answers the OAuth queries: the consent page's request and an agent's connected clients.
// Owners and admins only (permission agents).
type Reader struct {
	store *store.Store
	now   func() time.Time
}

// NewReader reads through st; now is the clock a request's expiry is read against (nil: time.Now).
func NewReader(st *store.Store, now func() time.Time) *Reader {
	if now == nil {
		now = time.Now
	}
	return &Reader{store: st, now: now}
}

func (r *Reader) read(ctx context.Context, actor *command.Actor, fn store.TxFunc) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errors.New("oauth: a query needs an actor with a workspace")
	}
	if !command.Allowed(actor, command.PermAgents) {
		return command.ErrForbidden
	}
	if err := r.store.WithTenant(ctx, actor.Workspace, fn); err != nil {
		return fmt.Errorf("oauth: read: %w", err)
	}
	return nil
}

// Request is the pending authorisation request with the id; ErrRequestNotFound when the workspace has
// none, or it expired or was decided.
func (r *Reader) Request(ctx context.Context, actor *command.Actor, id uuid.UUID) (ConnectRequest, error) {
	var out ConnectRequest
	err := r.read(ctx, actor, func(q *db.Queries, _ pgx.Tx) error {
		req, err := q.GetOAuthRequest(ctx, db.GetOAuthRequestParams{WorkspaceID: actor.Workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRequestNotFound
		}
		if err != nil {
			return fmt.Errorf("read the request: %w", err)
		}
		if req.DecidedAt != nil || !r.now().Before(req.ExpiresAt) {
			return ErrRequestNotFound
		}
		out = requestFrom(&req)
		return nil
	})
	return out, err
}

// Grants lists the agent's connected clients, disconnected ones too, newest first; agent's
// ErrAgentNotFound when the workspace has no such agent.
func (r *Reader) Grants(ctx context.Context, actor *command.Actor, agentID uuid.UUID) ([]ClientGrant, error) {
	out := []ClientGrant{}
	err := r.read(ctx, actor, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.GetAgent(ctx, db.GetAgentParams{WorkspaceID: actor.Workspace, ID: agentID}); errors.Is(err, pgx.ErrNoRows) {
			return agent.ErrAgentNotFound
		} else if err != nil {
			return fmt.Errorf("read the agent: %w", err)
		}
		rows, err := q.ListOAuthGrants(ctx, db.ListOAuthGrantsParams{WorkspaceID: actor.Workspace, AgentID: agentID})
		if err != nil {
			return fmt.Errorf("list the grants: %w", err)
		}
		for i := range rows {
			out = append(out, grantFrom(&rows[i]))
		}
		return nil
	})
	return out, err
}
