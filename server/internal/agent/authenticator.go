package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The rates one agent may send requests at, whichever of its tokens it uses (R-3.13.6; docs/proposals/
// agents.md §3.2): commands and reads are counted apart.
const (
	CommandsPerMinute = 120
	CommandBurst      = 30
	ReadsPerMinute    = 600
	ReadBurst         = 100
)

// touchInterval is how often a token's last use is written at most.
const touchInterval = 5 * time.Minute

// ErrInsufficientScope is the answer to a token that may not do what the request asks: a command with
// a crm:read token.
var ErrInsufficientScope = &command.Error{
	Kind: command.KindForbidden, Code: "insufficient_scope",
	Detail: "this token may only read: create a token with crm:write to run commands",
}

// Authenticator finds the agent whose API token a bearer request presents.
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

// Verifier is Verify for requests that need the scope: the bearer authenticator of the queries takes
// it with ScopeRead, that of the commands with ScopeWrite.
func (a *Authenticator) Verifier(need Scope) func(ctx context.Context, ws uuid.UUID, token string) (command.Actor, error) {
	return func(ctx context.Context, ws uuid.UUID, token string) (command.Actor, error) {
		return a.Verify(ctx, ws, token, need)
	}
}

// Verify answers the actor of the agent whose token this is, in the workspace: kind agent, the member
// role, the agent's line access and policy as they are now. A token of another form, unknown here,
// revoked or expired, or of a deactivated agent is command.ErrUnauthenticated, the same answer for
// each; a token without the scope the request needs is ErrInsufficientScope (R-3.13.5). It records the
// token's use, at most once per 5 minutes.
func (a *Authenticator) Verify(ctx context.Context, ws uuid.UUID, token string, need Scope) (command.Actor, error) {
	hash, ok := ParseToken(token)
	if !ok || ws == uuid.Nil {
		return command.Actor{}, command.ErrUnauthenticated
	}
	now := a.now()
	var (
		actor  command.Actor
		found  bool
		scoped bool
	)
	err := a.store.WithTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		row, err := q.GetAgentTokenByHash(ctx, db.GetAgentTokenByHashParams{WorkspaceID: ws, TokenHash: hash})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the token: %w", err)
		}
		found = row.RevokedAt == nil && now.Before(row.ExpiresAt) && Status(row.AgentStatus) == StatusActive
		if !found {
			return nil
		}
		if scoped = slices.Contains(row.Scopes, string(need)); !scoped {
			return nil
		}
		if actor, err = actorOf(ctx, q, ws, &row); err != nil {
			return err
		}
		if row.LastUsedAt != nil && now.Sub(*row.LastUsedAt) < touchInterval {
			return nil
		}
		if err := q.TouchAgentToken(ctx, db.TouchAgentTokenParams{WorkspaceID: ws, ID: row.ID, Now: now, StaleBefore: now.Add(-touchInterval)}); err != nil {
			return fmt.Errorf("record the token's use: %w", err)
		}
		return nil
	})
	switch {
	case err != nil:
		return command.Actor{}, fmt.Errorf("agent: authenticate: %w", err)
	case !found:
		return command.Actor{}, command.ErrUnauthenticated
	case !scoped:
		return command.Actor{}, ErrInsufficientScope
	}
	return actor, nil
}

// actorOf is the actor of the token's agent, its lines and policy read in the same transaction.
func actorOf(ctx context.Context, q *db.Queries, ws uuid.UUID, row *db.GetAgentTokenByHashRow) (command.Actor, error) {
	return ActorOf(ctx, q, ws, row.AgentID, row.AgentName, row.AgentAllLines)
}

// ActorOf is the actor an agent's credentials act as: kind agent, the member role, the agent's line
// access and policy as they are now, read through q. Every credential of an agent (its API tokens,
// the OAuth access tokens of its grants) acts as this one actor, so a restriction added here reaches
// them all.
func ActorOf(ctx context.Context, q *db.Queries, ws, agentID uuid.UUID, name string, allLines bool) (command.Actor, error) {
	a := db.Agent{WorkspaceID: ws, ID: agentID, AllLines: allLines}
	lines, err := readLines(ctx, q, &a)
	if err != nil {
		return command.Actor{}, err
	}
	overrides, err := readOverrides(ctx, q, ws, agentID)
	if err != nil {
		return command.Actor{}, err
	}
	// AgentPolicyFrom leaves out an override that governs nothing (a renamed command, a propose on a
	// read), so it can never make the actor invalid.
	return command.Actor{
		Kind: command.ActorAgent, ID: agentID, Workspace: ws, Role: command.RoleMember,
		Lines: command.LineAccessOf(allLines, lines), Policy: command.AgentPolicyFrom(name, overrides),
	}, nil
}
