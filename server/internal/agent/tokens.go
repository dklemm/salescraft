package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Scope is what an API token lets its agent do (R-3.13.5).
type Scope string

// The scopes of a token.
const (
	// ScopeRead reads: the queries. Every token has it.
	ScopeRead Scope = "crm:read"
	// ScopeWrite runs commands, besides reading.
	ScopeWrite Scope = "crm:write"
)

// Scopes are every scope, in the order a token lists them.
var Scopes = []Scope{ScopeRead, ScopeWrite}

// ExpiryDays are the lifetimes a token may be given, in days; DefaultExpiryDays when none is chosen.
// No token lives for ever (docs/assumptions/agents.md#a8).
var ExpiryDays = []int{30, 90, 365}

// DefaultExpiryDays is the lifetime of a token created without one.
const DefaultExpiryDays = 90

// ErrTokenNotFound is the answer for a token id that names no agent token of this workspace.
var ErrTokenNotFound = command.NotFound("agent_token_not_found", "no such agent token in this workspace")

// AgentToken is an agent's API token as the API shows it: never the token, only its last 4 characters.
type AgentToken struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is
	ID         uuid.UUID           `json:"id"`
	AgentID    uuid.UUID           `json:"agentId"`
	Name       string              `json:"name"`
	Scopes     []Scope             `json:"scopes" nullable:"false" enum:"crm:read,crm:write" doc:"crm:read (the queries), and crm:write (the commands) when given"`
	TokenHint  string              `json:"tokenHint" pattern:"^[A-Za-z0-9_-]{4}$" doc:"The token's last 4 characters, to recognise it"`
	CreatedAt  time.Time           `json:"createdAt"`
	CreatedBy  contact.Attribution `json:"createdBy"`
	ExpiresAt  time.Time           `json:"expiresAt" doc:"When it stops working"`
	RevokedAt  *time.Time          `json:"revokedAt,omitempty" doc:"When it was revoked; absent while it is in use"`
	LastUsedAt *time.Time          `json:"lastUsedAt,omitempty" doc:"When it last authenticated a request, to within 5 minutes; absent if it never has"`
}

func tokenFrom(t *db.AgentToken) AgentToken {
	scopes := make([]Scope, len(t.Scopes))
	for i, s := range t.Scopes {
		scopes[i] = Scope(s)
	}
	return AgentToken{
		ID: t.ID, AgentID: t.AgentID, Name: t.Name, Scopes: scopes, TokenHint: t.TokenHint, CreatedAt: t.CreatedAt,
		CreatedBy: contact.Attribution{Kind: command.ActorKind(t.CreatedByKind), ID: t.CreatedByID},
		ExpiresAt: t.ExpiresAt, RevokedAt: t.RevokedAt, LastUsedAt: t.LastUsedAt,
	}
}

func tokenRefs(t *db.AgentToken) []command.EntityRef {
	return []command.EntityRef{{Type: "agent_token", ID: t.ID}, ref(t.AgentID)}
}

// normalScopes is the scopes in their order without repeats, refused unless they are crm:read alone
// or with crm:write.
func normalScopes(given []Scope) ([]string, error) {
	var out []string
	for _, s := range Scopes {
		if slices.Contains(given, s) {
			out = append(out, string(s))
		}
	}
	for _, s := range given {
		if !slices.Contains(Scopes, s) {
			return nil, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("scope %q is not crm:read or crm:write", s))
		}
	}
	if !slices.Contains(given, ScopeRead) {
		return nil, command.Invalid(command.CodeInvalidInput, "every token reads: give crm:read, and crm:write besides it to run commands")
	}
	return out, nil
}

// CreateTokenInput is the input of agent_token.create.
type CreateTokenInput struct {
	AgentID       uuid.UUID `json:"agentId"`
	Name          string    `json:"name" minLength:"1" maxLength:"100" doc:"What the token is for, e.g. Nightly triage on the build server; surrounding spaces are dropped"`
	Scopes        []Scope   `json:"scopes" nullable:"false" minItems:"1" maxItems:"2" enum:"crm:read,crm:write" doc:"crm:read to read (always needed), crm:write besides it to run commands"`
	ExpiresInDays int       `json:"expiresInDays,omitempty" enum:"30,90,365" doc:"How long it works: 30, 90 or 365 days; absent: 90"`
}

// Validate refuses a blank name, scopes without crm:read or with an unknown one, and a lifetime that
// is not one of ExpiryDays.
func (in CreateTokenInput) Validate() error {
	if err := command.CheckLine("the name", in.Name, MaxName); err != nil {
		return fmt.Errorf("check the name: %w", err)
	}
	if _, err := normalScopes(in.Scopes); err != nil {
		return err
	}
	if in.ExpiresInDays != 0 && !slices.Contains(ExpiryDays, in.ExpiresInDays) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("expiresInDays %d is not 30, 90 or 365", in.ExpiresInDays))
	}
	return nil
}

// VersionOf says creating a token checks no version.
func (CreateTokenInput) VersionOf() string { return command.NoVersion }

// CreatedAgentToken is the answer of agent_token.create: the token's record and, this once, the token.
type CreatedAgentToken struct {
	AgentToken
	Secret string `json:"token,omitempty" doc:"The token (crm_at_ and 43 characters), shown only in this answer: store it with your agent now and send it as Authorization: Bearer <token>. A replay under the Idempotency-Key leaves it out."`
}

// EventResult keeps the record without the token in the event and the idempotency result.
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o CreatedAgentToken) EventResult() any {
	o.Secret = ""
	return o
}

// CreateToken creates an API token for an agent (R-3.13.5).
var CreateToken = command.Define(command.Info{
	Name: "agent_token.create", Permission: command.PermAgents,
	Summary: "Create an API token for an agent",
	Description: "The answer holds the token, shown only once; the server keeps only its SHA-256 and its last 4 characters. " +
		"It works until it expires or is revoked, and only while its agent is active. " +
		"An unknown agent is 404 agent_not_found; a deactivated one gets no token (409 agent_deactivated).",
}, createToken)

func createToken(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateTokenInput) (CreatedAgentToken, []command.EntityRef, error) {
	a, _, err := lockAgent(ctx, tx, actor, in.AgentID)
	if err != nil {
		return CreatedAgentToken{}, nil, err
	}
	if Status(a.Status) != StatusActive {
		return CreatedAgentToken{}, nil, ErrDeactivated
	}
	scopes, err := normalScopes(in.Scopes)
	if err != nil {
		return CreatedAgentToken{}, nil, err
	}
	days := in.ExpiresInDays
	if days == 0 {
		days = DefaultExpiryDays
	}
	id, err := uuid.NewV7()
	if err != nil {
		return CreatedAgentToken{}, nil, fmt.Errorf("agent token id: %w", err)
	}
	secret, hash, hint := NewToken()
	kind, by := contact.Creator(actor)
	t, err := tx.Q.CreateAgentToken(ctx, db.CreateAgentTokenParams{
		WorkspaceID: actor.Workspace, ID: id, AgentID: a.ID, Name: strings.TrimSpace(in.Name), Scopes: scopes,
		TokenHash: hash, TokenHint: hint, CreatedByKind: kind, CreatedByID: by,
		ExpiresAt: tx.Now().Add(time.Duration(days) * 24 * time.Hour),
	})
	if err != nil {
		return CreatedAgentToken{}, nil, fmt.Errorf("create the agent token: %w", err)
	}
	return CreatedAgentToken{AgentToken: tokenFrom(&t), Secret: secret}, tokenRefs(&t), nil
}

// RevokeTokenInput names an agent token.
type RevokeTokenInput struct {
	TokenID uuid.UUID `json:"tokenId"`
}

// VersionOf says revoking a token checks no version.
func (RevokeTokenInput) VersionOf() string { return command.NoVersion }

// RevokeToken revokes an agent's token for good (R-3.13.5).
var RevokeToken = command.Define(command.Info{
	Name: "agent_token.revoke", Permission: command.PermAgents,
	Summary:     "Revoke an agent's API token",
	Description: "From now on, requests with the token are 401 unauthenticated. Revoking a revoked token changes nothing. An unknown token is 404 agent_token_not_found.",
}, revokeToken)

func revokeToken(ctx context.Context, tx command.Tx, actor *command.Actor, in RevokeTokenInput) (AgentToken, []command.EntityRef, error) {
	locked, err := tx.Q.LockAgentToken(ctx, db.LockAgentTokenParams{WorkspaceID: actor.Workspace, ID: in.TokenID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return AgentToken{}, nil, fmt.Errorf("agent token %s: %w", in.TokenID, ErrTokenNotFound)
	case err != nil:
		return AgentToken{}, nil, fmt.Errorf("read the agent token: %w", err)
	}
	t, err := tx.Q.RevokeAgentToken(ctx, db.RevokeAgentTokenParams{WorkspaceID: actor.Workspace, ID: locked.ID})
	if err != nil {
		return AgentToken{}, nil, fmt.Errorf("revoke the agent token: %w", err)
	}
	return tokenFrom(&t), tokenRefs(&t), nil
}
