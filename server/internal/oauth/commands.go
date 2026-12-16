package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Lifetimes (docs/SPEC.md R-3.13.13 to R-3.13.15).
const (
	// RequestLifetime is how long an authorisation request waits for its decision on the consent page.
	RequestLifetime = 10 * time.Minute
	// CodeLifetime is how long an authorisation code may be exchanged, once.
	CodeLifetime = 60 * time.Second
	// AccessTokenLifetime is how long an access token works.
	AccessTokenLifetime = time.Hour
	// RefreshTokenLifetime is how long a refresh token works after it was issued; each use rotates it.
	RefreshTokenLifetime = 30 * 24 * time.Hour
	// UnusedClientLifetime is how long a dynamically registered client that was never used is kept.
	UnusedClientLifetime = 24 * time.Hour
	// touchInterval is how often a grant's last use is written at most.
	touchInterval = 5 * time.Minute
)

// ClientKind is how a client made itself known.
type ClientKind string

// The kinds of client.
const (
	// ClientMetadataDocument: its client_id is the https URL of its Client ID Metadata Document.
	ClientMetadataDocument ClientKind = "metadata_document"
	// ClientRegistered: it registered dynamically (RFC 7591); its client_id is crmd's.
	ClientRegistered ClientKind = "registered"
)

// scopeStrings is the scopes as the database keeps them.
func scopeStrings(s []agent.Scope) []string {
	out := make([]string, len(s))
	for i := range s {
		out[i] = string(s[i])
	}
	return out
}

// scopesOf is the scopes the database keeps, as the API shows them.
func scopesOf(s []string) []agent.Scope {
	out := make([]agent.Scope, len(s))
	for i := range s {
		out[i] = agent.Scope(s[i])
	}
	return out
}

// ConnectRequest is an authorisation request as the consent page shows it.
type ConnectRequest struct {
	ID           uuid.UUID     `json:"id"`
	ClientID     string        `json:"clientId" doc:"The client's id: the URL of its metadata document, or the id crmd gave it when it registered"`
	ClientName   string        `json:"clientName" doc:"The name the client gave itself: data it told, never verified"`
	ClientKind   ClientKind    `json:"clientKind" enum:"metadata_document,registered" doc:"metadata_document: the client is known by the https URL of its metadata document; registered: it registered itself with crmd"`
	RedirectURI  string        `json:"redirectUri" doc:"Where the browser goes back to once the request is answered"`
	RedirectHost string        `json:"redirectHost" doc:"The host of redirectUri (or an app's own scheme, e.g. cursor:)"`
	Scopes       []agent.Scope `json:"scopes" nullable:"false" enum:"crm:read,crm:write" doc:"What the client asks for: crm:read, and crm:write to run commands"`
	ExpiresAt    time.Time     `json:"expiresAt" doc:"Until when it can be answered"`
}

func requestFrom(r *db.OauthRequest) ConnectRequest {
	return ConnectRequest{
		ID: r.ID, ClientID: r.ClientID, ClientName: r.ClientName, ClientKind: ClientKind(r.ClientKind), RedirectURI: r.RedirectUri,
		RedirectHost: RedirectHost(r.RedirectUri), Scopes: scopesOf(r.Scopes), ExpiresAt: r.ExpiresAt,
	}
}

// ClientGrant is a client connected to an agent, as the API shows it.
type ClientGrant struct {
	ID           uuid.UUID           `json:"id"`
	AgentID      uuid.UUID           `json:"agentId"`
	ClientID     string              `json:"clientId"`
	ClientName   string              `json:"clientName" doc:"The name the client gave itself: data it told, never verified"`
	ClientKind   ClientKind          `json:"clientKind" enum:"metadata_document,registered"`
	RedirectHost string              `json:"redirectHost"`
	Scopes       []agent.Scope       `json:"scopes" nullable:"false" enum:"crm:read,crm:write"`
	CreatedAt    time.Time           `json:"createdAt"`
	CreatedBy    contact.Attribution `json:"createdBy" doc:"Who connected it"`
	RevokedAt    *time.Time          `json:"revokedAt,omitempty" doc:"When it was disconnected; absent while connected"`
	LastUsedAt   *time.Time          `json:"lastUsedAt,omitempty" doc:"When its tokens were last used, to within 5 minutes; absent if never"`
}

func grantFrom(g *db.OauthGrant) ClientGrant {
	return ClientGrant{
		ID: g.ID, AgentID: g.AgentID, ClientID: g.ClientID, ClientName: g.ClientName, ClientKind: ClientKind(g.ClientKind),
		RedirectHost: RedirectHost(g.RedirectUri), Scopes: scopesOf(g.Scopes), CreatedAt: g.CreatedAt,
		CreatedBy: contact.Attribution{Kind: command.ActorKind(g.CreatedByKind), ID: g.CreatedByID}, RevokedAt: g.RevokedAt, LastUsedAt: g.LastUsedAt,
	}
}

func grantRef(id uuid.UUID) command.EntityRef { return command.EntityRef{Type: "oauth_grant", ID: id} }

func agentRef(id uuid.UUID) command.EntityRef { return command.EntityRef{Type: "agent", ID: id} }

// AuthorizeInput is the input of oauth.authorize.
type AuthorizeInput struct {
	RequestID uuid.UUID `json:"requestId" doc:"The connection request the consent page shows (#request=… of /connect)"`
	AgentID   uuid.UUID `json:"agentId" doc:"The active agent the client will act as"`
}

// VersionOf is command.NoVersion: oauth.authorize checks no version.
func (AuthorizeInput) VersionOf() string { return command.NoVersion }

// Authorized is the answer of oauth.authorize: the grant, and where the browser goes next.
type Authorized struct {
	Grant       ClientGrant `json:"grant"`
	RedirectURL string      `json:"redirectUrl,omitempty" doc:"The client's redirect URI with the code, state and iss: open it to finish connecting. Answered once: a retry under the same idempotency key answers the grant only"`
}

// EventResult keeps the grant only: the redirect URL carries the code.
func (a Authorized) EventResult() any { return Authorized{Grant: a.Grant} } //nolint:gocritic // hugeParam: the command layer finds this method on the output value

// DenyInput is the input of oauth.deny.
type DenyInput struct {
	RequestID uuid.UUID `json:"requestId" doc:"The connection request the consent page shows"`
}

// VersionOf is command.NoVersion: oauth.deny checks no version.
func (DenyInput) VersionOf() string { return command.NoVersion }

// Denied is the answer of oauth.deny.
type Denied struct {
	RedirectURL string `json:"redirectUrl,omitempty" doc:"The client's redirect URI with error=access_denied, the state and iss: open it to tell the client. Answered once: a retry under the same idempotency key answers nothing"`
}

// EventResult keeps nothing: the redirect URL carries the client's state, which is its own.
func (Denied) EventResult() any { return Denied{} }

// RevokeGrantInput is the input of oauth_grant.revoke.
type RevokeGrantInput struct {
	GrantID uuid.UUID `json:"grantId"`
}

// VersionOf is command.NoVersion: revoking checks no version.
func (RevokeGrantInput) VersionOf() string { return command.NoVersion }

// Commands are the OAuth commands adapters expose: deciding on the consent page (oauth.authorize,
// oauth.deny) and disconnecting a client (oauth_grant.revoke). Owners and admins (permission agents).
// now is the clock (nil: time.Now).
func Commands(now func() time.Time) []command.Command {
	if now == nil {
		now = time.Now
	}
	return []command.Command{
		command.Define(command.Info{
			Name: "oauth.authorize", Permission: command.PermAgents, Summary: "Connect a client to an agent",
			Description: "Approves a connection request on the consent page: the client gets a grant bound to the active agent, and the answer's redirectUrl " +
				"takes the browser back to it with a single-use code (60 seconds) it exchanges for tokens. A request expired or decided already, or of another workspace, " +
				"is 404 oauth_request_not_found; an unknown agent is 404 agent_not_found; a deactivated agent 409 agent_deactivated. Owners and admins only.",
		}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in AuthorizeInput) (Authorized, []command.EntityRef, error) {
			return authorize(ctx, tx, actor, in, now())
		}),
		command.Define(command.Info{
			Name: "oauth.deny", Permission: command.PermAgents, Summary: "Refuse a connection request",
			Description: "Refuses a connection request on the consent page: the answer's redirectUrl tells the client error=access_denied. " +
				"A request expired or decided already, or of another workspace, is 404 oauth_request_not_found. Owners and admins only.",
		}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in DenyInput) (Denied, []command.EntityRef, error) {
			req, err := lockRequest(ctx, tx, actor.Workspace, in.RequestID, now())
			if err != nil {
				return Denied{}, nil, err
			}
			if err := tx.Q.DecideOAuthRequest(ctx, db.DecideOAuthRequestParams{WorkspaceID: req.WorkspaceID, ID: req.ID, Now: now()}); err != nil {
				return Denied{}, nil, fmt.Errorf("oauth: decide the request: %w", err)
			}
			redirect := withParams(req.RedirectUri, url.Values{"error": {"access_denied"}, "state": {deref(req.State)}, "iss": {issuerOf(req.Resource)}})
			return Denied{RedirectURL: redirect}, []command.EntityRef{{Type: "oauth_request", ID: req.ID}}, nil
		}),
		command.Define(command.Info{
			Name: "oauth_grant.revoke", Permission: command.PermAgents, Summary: "Disconnect a client",
			Description: "Revokes a connected client's grant and every token of it, at once; revoking it again changes nothing. An unknown grant is 404 oauth_grant_not_found. Owners and admins only.",
		}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in RevokeGrantInput) (ClientGrant, []command.EntityRef, error) {
			g, err := revokeGrant(ctx, tx.Q, actor.Workspace, in.GrantID, now())
			if err != nil {
				return ClientGrant{}, nil, err
			}
			return grantFrom(&g), []command.EntityRef{grantRef(g.ID), agentRef(g.AgentID)}, nil
		}),
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// issuerOf is the issuer of a workspace's resource: its origin, the resource without /mcp.
func issuerOf(resource string) string { return strings.TrimSuffix(resource, ResourcePath) }

// lockRequest is the pending request with the id, locked: ErrRequestNotFound when there is none, or
// it expired or was decided.
func lockRequest(ctx context.Context, tx command.Tx, ws, id uuid.UUID, now time.Time) (db.OauthRequest, error) {
	req, err := tx.Q.LockOAuthRequest(ctx, db.LockOAuthRequestParams{WorkspaceID: ws, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.OauthRequest{}, ErrRequestNotFound
	}
	if err != nil {
		return db.OauthRequest{}, fmt.Errorf("oauth: read the request: %w", err)
	}
	if req.DecidedAt != nil || !now.Before(req.ExpiresAt) {
		return db.OauthRequest{}, ErrRequestNotFound
	}
	return req, nil
}

func authorize(ctx context.Context, tx command.Tx, actor *command.Actor, in AuthorizeInput, now time.Time) (Authorized, []command.EntityRef, error) {
	req, err := lockRequest(ctx, tx, actor.Workspace, in.RequestID, now)
	if err != nil {
		return Authorized{}, nil, err
	}
	ag, err := tx.Q.LockAgent(ctx, db.LockAgentParams{WorkspaceID: actor.Workspace, ID: in.AgentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Authorized{}, nil, agent.ErrAgentNotFound
	}
	if err != nil {
		return Authorized{}, nil, fmt.Errorf("oauth: read the agent: %w", err)
	}
	if agent.Status(ag.Status) != agent.StatusActive {
		return Authorized{}, nil, agent.ErrDeactivated
	}
	g, err := tx.Q.CreateOAuthGrant(ctx, db.CreateOAuthGrantParams{
		WorkspaceID: actor.Workspace, ID: uuid.Must(uuid.NewV7()), AgentID: ag.ID, ClientID: req.ClientID, ClientKind: req.ClientKind,
		ClientName: req.ClientName, RedirectUri: req.RedirectUri, Scopes: req.Scopes, CreatedByKind: string(actor.Kind), CreatedByID: actorID(actor),
	})
	if err != nil {
		return Authorized{}, nil, fmt.Errorf("oauth: store the grant: %w", err)
	}
	code, hash := newSecret(CodePrefix)
	if err := tx.Q.CreateOAuthCode(ctx, db.CreateOAuthCodeParams{
		WorkspaceID: actor.Workspace, ID: uuid.Must(uuid.NewV7()), GrantID: g.ID, CodeHash: hash, CodeChallenge: req.CodeChallenge,
		RedirectUri: req.RedirectUri, Resource: req.Resource, CreatedAt: now, ExpiresAt: now.Add(CodeLifetime),
	}); err != nil {
		return Authorized{}, nil, fmt.Errorf("oauth: store the code: %w", err)
	}
	if err := tx.Q.DecideOAuthRequest(ctx, db.DecideOAuthRequestParams{WorkspaceID: actor.Workspace, ID: req.ID, Now: now}); err != nil {
		return Authorized{}, nil, fmt.Errorf("oauth: decide the request: %w", err)
	}
	if ClientKind(req.ClientKind) == ClientRegistered {
		if id, err := uuid.Parse(req.ClientID); err == nil {
			if err := tx.Q.TouchOAuthClient(ctx, db.TouchOAuthClientParams{WorkspaceID: actor.Workspace, ID: id, Now: now}); err != nil {
				return Authorized{}, nil, fmt.Errorf("oauth: record the client's use: %w", err)
			}
		}
	}
	redirect := withParams(req.RedirectUri, url.Values{"code": {code}, "state": {deref(req.State)}, "iss": {issuerOf(req.Resource)}})
	return Authorized{Grant: grantFrom(&g), RedirectURL: redirect}, []command.EntityRef{grantRef(g.ID), agentRef(ag.ID)}, nil
}

// actorID is the actor's id for a created_by column: none for crmd itself.
func actorID(a *command.Actor) *uuid.UUID {
	if a.Kind == command.ActorSystem {
		return nil
	}
	id := a.ID
	return &id
}

// revokeGrant revokes the grant and its tokens and answers it as it is then; ErrGrantNotFound for one
// that is not the workspace's.
func revokeGrant(ctx context.Context, q *db.Queries, ws, id uuid.UUID, now time.Time) (db.OauthGrant, error) {
	if _, err := q.LockOAuthGrant(ctx, db.LockOAuthGrantParams{WorkspaceID: ws, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return db.OauthGrant{}, ErrGrantNotFound
	} else if err != nil {
		return db.OauthGrant{}, fmt.Errorf("oauth: read the grant: %w", err)
	}
	if err := q.RevokeOAuthGrant(ctx, db.RevokeOAuthGrantParams{WorkspaceID: ws, ID: id, Now: now}); err != nil {
		return db.OauthGrant{}, fmt.Errorf("oauth: revoke the grant: %w", err)
	}
	g, err := q.LockOAuthGrant(ctx, db.LockOAuthGrantParams{WorkspaceID: ws, ID: id})
	if err != nil {
		return db.OauthGrant{}, fmt.Errorf("oauth: read the grant: %w", err)
	}
	return g, nil
}

// normalScopes is the scopes of a request's scope parameter (space-separated): crm:read alone, or
// crm:read with crm:write (crm:write alone asks for both). Absent asks for both; values crmd does not
// know are ignored, and a parameter of only such values is refused (ok false).
func normalScopes(param string) ([]string, bool) {
	fields := strings.Fields(param)
	if len(fields) == 0 {
		return scopeStrings(agent.Scopes), true
	}
	read, write := false, false
	for _, f := range fields {
		switch agent.Scope(f) {
		case agent.ScopeRead:
			read = true
		case agent.ScopeWrite:
			write = true
		}
	}
	switch {
	case write:
		return scopeStrings(agent.Scopes), true
	case read:
		return []string{string(agent.ScopeRead)}, true
	}
	return nil, false
}

// hasScope reports whether the scopes the database keeps include s.
func hasScope(scopes []string, s agent.Scope) bool { return slices.Contains(scopes, string(s)) }
