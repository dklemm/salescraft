package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// resourceKey holds the resource a request was made to: the workspace's /mcp, set by AtResource.
type resourceKey struct{}

// AtResource serves next as the protected resource: requests it serves, and the requests it makes in
// the same context (MCP tool calls are REST requests made inside crmd), may present access tokens
// issued for resource (docs/SPEC.md R-3.13.15). Anywhere else an access token is no token.
func AtResource(resource func(*http.Request) string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), resourceKey{}, resource(r))))
	})
}

// resourceFrom is the resource of the request's context, if it was made to one.
func resourceFrom(ctx context.Context) (string, bool) {
	r, ok := ctx.Value(resourceKey{}).(string)
	return r, ok && r != ""
}

// ErrInsufficientScope is the answer to an access token that may not do what the request asks: a
// command with a crm:read token. The remedy is the client's, not an owner's: connecting again.
var ErrInsufficientScope = &command.Error{
	Kind: command.KindForbidden, Code: "insufficient_scope",
	Detail: "this connection may only read: connect again asking for crm:write to run commands",
}

// Authenticator finds the agent whose OAuth access token a request presents.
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

// Verify answers the actor of the agent an access token of the workspace acts as: kind agent, the
// member role, the agent's line access and policy as they are now. A token of another form, unknown
// here, revoked, expired, of a revoked grant or a deactivated agent, or issued for another resource
// than the one the request was made to (AtResource; none outside it) is command.ErrUnauthenticated, the
// same answer for each; a token (or its grant) without the scope the request needs is
// ErrInsufficientScope. It records the grant's use, at most once per 5 minutes.
func (a *Authenticator) Verify(ctx context.Context, ws uuid.UUID, token string, need agent.Scope) (command.Actor, error) {
	hash, ok := ParseSecret(AccessTokenPrefix, token)
	resource, at := resourceFrom(ctx)
	if !ok || !at || ws == uuid.Nil {
		return command.Actor{}, command.ErrUnauthenticated
	}
	now := a.now()
	var (
		actor         command.Actor
		found, scoped bool
	)
	err := a.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		row, err := q.GetOAuthAccessToken(ctx, db.GetOAuthAccessTokenParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the token: %w", err)
		}
		found = row.RevokedAt == nil && row.GrantRevokedAt == nil && now.Before(row.ExpiresAt) &&
			agent.Status(row.AgentStatus) == agent.StatusActive && sameResource(row.Resource, resource)
		if !found {
			return nil
		}
		if scoped = hasScope(row.TokenScopes, need) && hasScope(row.Scopes, need); !scoped {
			return nil
		}
		if actor, err = agent.ActorOf(ctx, q, ws, row.AgentID, row.AgentName, row.AgentAllLines); err != nil {
			return fmt.Errorf("the agent's actor: %w", err)
		}
		if row.GrantLastUsedAt != nil && now.Sub(*row.GrantLastUsedAt) < touchInterval {
			return nil
		}
		if err := q.TouchOAuthGrant(ctx, db.TouchOAuthGrantParams{WorkspaceID: ws, ID: row.GrantID, Now: now, StaleBefore: now.Add(-touchInterval)}); err != nil {
			return fmt.Errorf("record the grant's use: %w", err)
		}
		return nil
	})
	switch {
	case err != nil:
		return command.Actor{}, fmt.Errorf("oauth: authenticate: %w", err)
	case !found:
		return command.Actor{}, command.ErrUnauthenticated
	case !scoped:
		return command.Actor{}, ErrInsufficientScope
	}
	return actor, nil
}
